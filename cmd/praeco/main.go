package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/justdavinci/praeco-bot/internal/admission"
	"github.com/justdavinci/praeco-bot/internal/anagram"
	"github.com/justdavinci/praeco-bot/internal/bot"
	"github.com/justdavinci/praeco-bot/internal/calculus"
	"github.com/justdavinci/praeco-bot/internal/config"
	"github.com/justdavinci/praeco-bot/internal/duellum"
	"github.com/justdavinci/praeco-bot/internal/fabula"
	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"github.com/justdavinci/praeco-bot/internal/governance"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/liturgy"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	"github.com/justdavinci/praeco-bot/internal/safety"
	"github.com/justdavinci/praeco-bot/internal/schedule"
	"github.com/justdavinci/praeco-bot/internal/scripture"
	"github.com/justdavinci/praeco-bot/internal/updates"
	_ "github.com/mattn/go-sqlite3"
	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func sqliteDSN(dir, name string) (string, error) {
	p, err := filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "file", Path: p, RawQuery: "_foreign_keys=on&_busy_timeout=5000"}).String(), nil
}

func openWhatsApp(ctx context.Context, c config.Config) (*whatsmeow.Client, *sqlstore.Container, error) {
	dsn, err := sqliteDSN(c.DataDir, "session.sqlite")
	if err != nil {
		return nil, nil, err
	}
	db, err := sqlstore.New(ctx, "sqlite3", dsn, waLog.Noop)
	if err != nil {
		return nil, nil, err
	}
	d, err := db.GetFirstDevice(ctx)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	client := whatsmeow.NewClient(d, waLog.Noop)
	return client, db, nil
}

func pair(ctx context.Context, cli *whatsmeow.Client) error {
	if cli.Store.ID != nil {
		fmt.Println("An existing WhatsApp session is already stored. Use 'groups' or 'run'.")
		return nil
	}
	info, err := os.Stdout.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return errors.New("pair must run in a private interactive terminal (QR contains sensitive pairing data)")
	}
	qrCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	q, err := cli.GetQRChannel(qrCtx)
	if err != nil {
		return err
	}
	if err = cli.Connect(); err != nil {
		return err
	}
	defer cli.Disconnect()
	for {
		select {
		case <-qrCtx.Done():
			return qrCtx.Err()
		case item, ok := <-q:
			if !ok {
				return errors.New("QR pairing ended without success")
			}
			switch item.Event {
			case "code":
				fmt.Println("Scan privately on WhatsApp > Linked devices > Link a device:")
				qrterminal.GenerateHalfBlock(item.Code, qrterminal.L, os.Stdout)
			case "success":
				fmt.Println("Paired. Session stored locally; never commit the data directory.")
				return nil
			case "error":
				return errors.New("pairing failed")
			default:
				return fmt.Errorf("pairing ended: %s", item.Event)
			}
		}
	}
}

func groups(ctx context.Context, cli *whatsmeow.Client) error {
	if cli.Store.ID == nil {
		return errors.New("no WhatsApp session; run 'praeco pair' first")
	}
	if err := cli.Connect(); err != nil {
		return err
	}
	defer cli.Disconnect()
	if !cli.WaitForConnection(45*time.Second) || !cli.IsLoggedIn() {
		return errors.New("WhatsApp did not authenticate")
	}
	q, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	gs, err := cli.GetJoinedGroups(q)
	if err != nil {
		return err
	}
	for _, g := range gs {
		fmt.Printf("%s\t%s\n", g.JID.String(), ledger.Clean(g.Name, 100))
	}
	return nil
}

func run(ctx context.Context, cli *whatsmeow.Client, c config.Config) error {
	if cli.Store.ID == nil {
		return errors.New("no WhatsApp session; run 'praeco pair' first")
	}
	group, err := bot.ParseGroup(c.GroupJID)
	if err != nil {
		return err
	}
	certGroup := group
	if c.CertamenJID != "" {
		certGroup, err = bot.ParseGroup(c.CertamenJID)
		if err != nil {
			return err
		}
		if certGroup == group {
			return errors.New("Certamen must be a separate group")
		}
	}
	admin := githubapi.New(c.AdminToken)
	startup, cancel := context.WithTimeout(ctx, 40*time.Second)
	err = admin.RequirePrivate(startup, c.AdminRepo)
	if err == nil {
		_, err = admin.Head(startup, c.AdminRepo, c.AdminBranch)
	}
	cancel()
	if err != nil {
		return fmt.Errorf("administrative repository check failed (initialize its configured branch and verify private access): %w", err)
	}
	dsn, err := sqliteDSN(c.DataDir, "state.sqlite")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	state, err := updates.NewState(db)
	if err != nil {
		return err
	}
	guard, err := safety.New(db, c.UserCooldown, c.FailureThreshold, c.FailurePause)
	if err != nil {
		return err
	}
	safetyState, err := guard.Status(ctx)
	if err != nil {
		return err
	}
	if safetyState.Hard {
		log.Printf("Persistent WhatsApp safety block: %s. Service will not connect; review account in official app.", safetyState.Reason)
		<-ctx.Done()
		return nil
	}
	cli.AutoReconnectHook = func(error) bool {
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		st, e := guard.Status(c)
		return e == nil && !st.Hard
	}
	wa := &bot.WhatsApp{Client: cli, Group: group, Guard: guard, Queue: safety.NewQueue(ctx, guard), Typing: c.Typing, TypingMin: c.TypingMin}
	gameWA := wa
	if certGroup != group {
		gameWA = &bot.WhatsApp{Client: cli, Group: certGroup, Guard: guard, Queue: wa.Queue, Typing: c.Typing, TypingMin: c.TypingMin}
	}
	var adminWA *bot.WhatsApp
	var admissions *admission.Monitor
	if c.AdminGroupJID != "" {
		adminGroup, e := bot.ParseGroup(c.AdminGroupJID)
		if e != nil || adminGroup == group || adminGroup == certGroup { return errors.New("invalid or overlapping administrative group") }
		adminWA = &bot.WhatsApp{Client: cli, Group: adminGroup, Guard: guard, Queue: wa.Queue, Typing: c.Typing, TypingMin: c.TypingMin}
		admissions = &admission.Monitor{API: admin, Sender: adminWA, DB: db, Repo: c.AdminRepo, Branch: c.AdminBranch, Interval: c.PollInterval, Location: c.Location, Logf: log.Printf}
		if err = admissions.Init(); err != nil { return err }
	}
	gov := &governance.Store{API: admin, Repo: c.AdminRepo, Branch: c.AdminBranch, Path: c.GovernancePath}
	notices := &schedule.Store{API: admin, Repo: c.AdminRepo, Branch: c.AdminBranch, Path: c.NoticesPath, Location: c.Location}
	planner := &schedule.Scheduler{DB: db, Notices: notices, Calendar: githubapi.New(c.MonitorToken), Repo: c.MonitorRepo, Branch: c.MonitorBranch, Path: c.CalendarPath, Group: group.String(), Name: c.Name, Location: c.Location, Interval: c.PollInterval, MentionDailyLimit: c.MentionDailyLimit, Sender: wa, Logf: log.Printf}
	if err = planner.Init(); err != nil {
		return err
	}
	game := &provocation.Game{DB: db, Source: provocation.Repository{API: admin, Repo: c.AdminRepo, Branch: c.AdminBranch, Path: c.ProvocationsPath, CuriositiesPath: c.CuriositiesPath}, Sender: gameWA, Group: certGroup.String(), StorageGroup: group.String(), ScheduleTimes: c.CertamenTimes, Location: c.Location, Logf: log.Printf}
	if err = game.Init(); err != nil {
		return err
	}
	words, err := anagram.Load()
	if err != nil {
		return err
	}
	anagramGame, err := anagram.New(gameWA, words)
	if err != nil {
		return err
	}
	anagramGame.Logf = log.Printf
	calculusGame := calculus.New(gameWA)
	calculusGame.Logf = log.Printf
	calculusGame.Store = &calculus.Store{DB: db, Scope: ledger.Fingerprint(group.String())}
	if err = calculusGame.Store.Init(); err != nil {
		return err
	}
	aenigmaGame,err:=calculus.NewAenigma(gameWA)
	if err!=nil {return err}
	aenigmaGame.Logf=log.Printf
	aenigmaGame.Store=&calculus.Store{DB:db,Scope:ledger.Fingerprint(group.String()+"\x00aenigma"),Aenigma:true}
	if err=aenigmaGame.Store.Init();err!=nil{return err}
	fabulaGame := fabula.New(gameWA)
	fabulaGame.Logf = log.Printf
	duelStore := duellum.Store{DB: db, Scope: ledger.Fingerprint(group.String())}
	if err = duelStore.Init(); err != nil {
		return err
	}
	duelGame := &duellum.Game{Store: duelStore, Source: provocation.Repository{API: admin, Repo: c.AdminRepo, Branch: c.AdminBranch, Path: c.DuelsPath}, Sender: gameWA, Logf: log.Printf}
	bible := scripture.New()
	liturgicalService := &liturgy.Service{Source: liturgy.NewClient(), Bible: bible}
	dailyLiturgy := &liturgy.Daily{DB: db, Group: group.String(), Location: c.Location, Source: liturgicalService, Sender: wa, Logf: log.Printf}
	if err = dailyLiturgy.Init(); err != nil {
		return err
	}
	warningStore := ledger.New(admin, c.AdminRepo, c.AdminBranch)
	warningStore.Protect = bot.ProtectMonarch(gov, wa)
	h := &bot.Handler{API: wa, Store: warningStore, Group: group.String(), Name: c.Name, MaxWarnings: c.MaxWarnings, Location: c.Location, Logf: log.Printf, Governance: gov, CalendarText: planner.CalendarText, Scripture: bible, Liturgy: liturgicalService, Provocation: game, Anagram: anagramGame, Calculus: calculusGame, Aenigma: aenigmaGame, Fabula: fabulaGame, Duellum: duelGame}
	var certHandler *bot.Handler
	if certGroup != group {
		h.RedirectChallenges = true
		h.RankingAPI = gameWA
		certHandler = &bot.Handler{API: gameWA, Group: certGroup.String(), Name: c.Name, Location: c.Location, Logf: log.Printf, Governance: gov, Provocation: game, Anagram: anagramGame, Calculus: calculusGame, Aenigma: aenigmaGame, Fabula: fabulaGame, Duellum: duelGame, CertamenOnly: true}
		log.Printf("Certamen separate group enabled; %d daily scheduled slots", len(c.CertamenTimes))
	}
	var publisher *governance.Publisher
	if c.PublicToken != "" {
		publisher = &governance.Publisher{Source: gov, Public: githubapi.New(c.PublicToken), Repo: c.MonitorRepo, Branch: c.MonitorBranch, Hierarchy: c.PublicHierarchyPath, History: c.PublicHistoryPath, Location: c.Location, Interval: c.PollInterval, Logf: log.Printf, Wake: make(chan struct{}, 1)}
		h.GovernanceChanged = publisher.Notify
	} else {
		log.Printf("public governance synchronization disabled; set PRAECO_PUBLIC_TOKEN to enable")
	}
	private := &bot.PrivateHandler{API: wa, Scheduler: planner, Provocation: game, Duellum: duelGame, DuelAPI: gameWA, Governance: gov, Liturgy: dailyLiturgy, Store: notices, Location: c.Location, Logf: log.Printf}
	if adminWA != nil { h.Administration = adminWA; private.Administration = adminWA }
	handlerID := wa.Start(ctx, h, private, certHandler)
	defer cli.RemoveEventHandler(handlerID)
	if err = cli.Connect(); err != nil {
		return fmt.Errorf("WhatsApp initial connect: %w", err)
	}
	defer cli.Disconnect()
	m := updates.Monitor{Fetcher: githubapi.New(c.MonitorToken), Sender: wa, State: state, Name: c.Name, Repo: c.MonitorRepo, Branch: c.MonitorBranch, Path: c.MonitorPath, Group: group.String(), Interval: c.PollInterval, AnnounceExisting: c.AnnounceExisting, AnnounceEdits: c.AnnounceEdits, Logf: log.Printf}
	log.Printf("Praeco running; announcement interval %s", c.PollInterval)
	plannerCtx, stopPlanner := context.WithCancel(ctx)
	plannerDone := make(chan struct{})
	go func() { defer close(plannerDone); planner.Run(plannerCtx) }()
	liturgyDone := make(chan struct{})
	go func() { defer close(liturgyDone); dailyLiturgy.Run(plannerCtx) }()
	gameDone := make(chan struct{})
	go func() { defer close(gameDone); game.Run(plannerCtx) }()
	anagramDone := make(chan struct{})
	go func() { defer close(anagramDone); anagramGame.Run(plannerCtx) }()
	calculusDone := make(chan struct{})
	go func() { defer close(calculusDone); calculusGame.Run(plannerCtx) }()
	aenigmaDone:=make(chan struct{})
	go func(){defer close(aenigmaDone);aenigmaGame.Run(plannerCtx)}()
	fabulaDone := make(chan struct{})
	go func() { defer close(fabulaDone); fabulaGame.Run(plannerCtx) }()
	duelDone := make(chan struct{})
	go func() { defer close(duelDone); duelGame.Run(plannerCtx) }()
	publisherDone := make(chan struct{})
	if publisher != nil {
		go func() { defer close(publisherDone); publisher.Run(plannerCtx) }()
	} else {
		close(publisherDone)
	}
	admissionDone := make(chan struct{})
	if admissions != nil { go func(){ defer close(admissionDone); admissions.Run(plannerCtx) }() } else { close(admissionDone) }
	m.Run(ctx)
	stopPlanner()
	<-admissionDone
	<-publisherDone
	<-plannerDone
	<-gameDone
	<-anagramDone
	<-calculusDone
	<-aenigmaDone
	<-fabulaDone
	<-duelDone
	<-liturgyDone
	return nil
}

func main() {
	// Session keys, databases and cached moderation metadata are private.
	syscall.Umask(0077)
	mode := "run"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	if len(os.Args) > 2 || (mode != "pair" && mode != "groups" && mode != "run" && mode != "safety-status") {
		fmt.Fprintln(os.Stderr, "Usage: praeco [pair|groups|run|safety-status]")
		os.Exit(2)
	}
	c, err := config.Load(mode == "run")
	if err != nil {
		log.Fatal(err)
	}
	if err = os.MkdirAll(c.DataDir, 0700); err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if mode == "safety-status" {
		dsn, e := sqliteDSN(c.DataDir, "state.sqlite")
		if e != nil {
			log.Fatal(e)
		}
		db, e := sql.Open("sqlite3", dsn)
		if e != nil {
			log.Fatal(e)
		}
		db.SetMaxOpenConns(1)
		defer db.Close()
		guard, e := safety.New(db, 4*time.Second, 3, 15*time.Minute)
		if e != nil {
			log.Fatal(e)
		}
		st, e := guard.Status(ctx)
		if e != nil {
			log.Fatal(e)
		}
		fmt.Println(st.String())
		return
	}
	instanceLock, err := lockInstance(c.DataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer instanceLock.Close()
	cli, container, err := openWhatsApp(ctx, c)
	if err != nil {
		log.Fatal(err)
	}
	switch mode {
	case "pair":
		err = pair(ctx, cli)
	case "groups":
		err = groups(ctx, cli)
	case "run":
		err = run(ctx, cli, c)
	}
	_ = container.Close()
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

// Package admission delivers new website submissions from the private administrative repository.
package admission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	"github.com/justdavinci/praeco-bot/internal/ledger"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const Directory = "ADMISSOES"

type Answers struct {
	Name string `json:"name"`
	Email string `json:"email"`
	WhatsApp string `json:"whatsapp,omitempty"`
	Area string `json:"area"`
	Reason string `json:"reason"`
	Contribution string `json:"contribution"`
	Activities string `json:"activities"`
	Skills string `json:"skills"`
}

type Terms struct {
	Rules bool `json:"rules"`
	Respect bool `json:"respect"`
	Purpose bool `json:"purpose"`
	PublicName bool `json:"publicName"`
	Privacy bool `json:"privacy"`
}

type Submission struct {
	Version int `json:"version"`
	ID string `json:"id"`
	SubmittedAt time.Time `json:"submitted_at"`
	Answers Answers `json:"answers"`
	Terms Terms `json:"terms"`
}

var submissionID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

var admissionPhone = regexp.MustCompile(`^\+?[0-9(). -]+$`)

func parse(path string, content []byte) (Submission, error) {
	var s Submission
	if err := json.Unmarshal(content, &s); err != nil { return s, errors.New("invalid admission JSON") }
	if s.Version != 1 || !submissionID.MatchString(s.ID) || path != Directory+"/"+s.ID+".json" || s.SubmittedAt.IsZero() ||
		strings.TrimSpace(s.Answers.Name) == "" || strings.TrimSpace(s.Answers.Email) == "" ||
		strings.TrimSpace(s.Answers.Area) == "" || strings.TrimSpace(s.Answers.Reason) == "" ||
		strings.TrimSpace(s.Answers.Contribution) == "" || strings.TrimSpace(s.Answers.Activities) == "" || strings.TrimSpace(s.Answers.Skills) == "" ||
		!s.Terms.Rules || !s.Terms.Respect || !s.Terms.Purpose || !s.Terms.Privacy {
		return s, errors.New("invalid admission record")
	}
	for _, field := range []struct{ value string; limit int }{{s.Answers.Name,80},{s.Answers.Email,160},{s.Answers.WhatsApp,40},{s.Answers.Area,500},{s.Answers.Reason,700},{s.Answers.Contribution,700},{s.Answers.Activities,700},{s.Answers.Skills,700}} {
		if len([]rune(field.value)) > field.limit { return s, errors.New("admission field exceeds limit") }
	}
	if s.Answers.WhatsApp != "" {
		if !admissionPhone.MatchString(s.Answers.WhatsApp) { return s, errors.New("invalid WhatsApp number") }
		digits := 0
		for _, ch := range s.Answers.WhatsApp { if ch >= '0' && ch <= '9' { digits++ } }
		minimum := 10
		if strings.HasPrefix(s.Answers.WhatsApp, "+") { minimum = 8 }
		if digits < minimum || digits > 15 { return s, errors.New("invalid WhatsApp number") }
	}
	return s,nil
}

func yes(v bool) string { if v {return "Sim"}; return "Não" }

func render(s Submission, source string, zone *time.Location) []string {
	if zone == nil {zone = time.UTC}
	a := s.Answers
	phone := a.WhatsApp
	if phone == "" {phone = "Não informado"}
	body := fmt.Sprintf("*Nome:* %s\n*E-mail:* %s\n*WhatsApp:* %s\n*Recebida:* %s\n\n*Áreas de interesse*\n%s\n\n*Motivação*\n%s\n\n*Contribuição*\n%s\n\n*Interesse em atividades coletivas*\n%s\n\n*Habilidades e conhecimentos*\n%s\n\n*Termos:* aceitos\n*Ciência do tratamento administrativo:* sim\n*Autoriza publicar primeiro nome:* %s", a.Name,a.Email,phone,s.SubmittedAt.In(zone).Format("02/01/2006 15:04"),a.Area,a.Reason,a.Contribution,a.Activities,a.Skills,yes(s.Terms.PublicName))
	parts := updates.Split(body, 2600)
	for i,p := range parts {
		parts[i] = fmt.Sprintf("🏛️ *ADMISSIO — NOVA CANDIDATURA*\n*Registro:* %s · %d/%d\n\n%s\n\nRegistro privado: %s",s.ID,i+1,len(parts),p,source)
	}
	return parts
}

type Repository interface {
	RequirePrivate(context.Context,string) error
	ListFiles(context.Context,string,string,string,string) (githubapi.Directory,error)
	GetFile(context.Context,string,string,string,string) (githubapi.File,error)
}

type Monitor struct {
	API Repository
	Sender updates.Sender
	DB *sql.DB
	Repo, Branch string
	Interval time.Duration
	Location *time.Location
	Logf func(string,...any)
}

func (m *Monitor) Init() error {
	_,err := m.DB.Exec(`
	 CREATE TABLE IF NOT EXISTS admission_seen (scope TEXT NOT NULL, path TEXT NOT NULL, PRIMARY KEY(scope,path));
	 CREATE TABLE IF NOT EXISTS admission_outbox (seq INTEGER PRIMARY KEY AUTOINCREMENT, scope TEXT NOT NULL, message_id TEXT NOT NULL UNIQUE, text TEXT NOT NULL);
	`)
	return err
}

func (m *Monitor) scope() string { return ledger.Fingerprint(m.Repo+"\x00"+m.Branch+"\x00"+Directory) }

func (m *Monitor) ingest(ctx context.Context, path string, messages []string) error {
	tx, err := m.DB.BeginTx(ctx,nil)
	if err != nil {return err}
	defer tx.Rollback()
	scope := m.scope()
	r,err := tx.ExecContext(ctx,"INSERT OR IGNORE INTO admission_seen(scope,path) VALUES(?,?)",scope,path)
	if err != nil {return err}
	n,err := r.RowsAffected(); if err != nil {return err}
	if n == 0 { return tx.Commit() }
	for i,text := range messages {
		id := "3EB0"+strings.ToUpper(ledger.Fingerprint(fmt.Sprintf("%s:%s:%d",scope,path,i))[:16])
		if _,err = tx.ExecContext(ctx,"INSERT INTO admission_outbox(scope,message_id,text) VALUES(?,?,?)",scope,id,text); err != nil {return err}
	}
	return tx.Commit()
}

func (m *Monitor) poll(ctx context.Context, etag string) (string,error) {
	d,err := m.API.ListFiles(ctx,m.Repo,m.Branch,Directory,etag)
	if githubapi.IsStatus(err,404) {return "",nil}
	if err != nil {return etag,err}
	if d.NotModified {return etag,nil}
	sort.Slice(d.Files,func(i,j int)bool{return d.Files[i].Path<d.Files[j].Path})
	var failed bool
	for _,file := range d.Files {
		p := file.Path
		if !strings.HasPrefix(p,Directory+"/") || !strings.HasSuffix(p,".json") || !submissionID.MatchString(strings.TrimSuffix(strings.TrimPrefix(p,Directory+"/"),".json")) {continue}
		var exists int
		if e := m.DB.QueryRowContext(ctx,"SELECT EXISTS(SELECT 1 FROM admission_seen WHERE scope=? AND path=?)",m.scope(),p).Scan(&exists); e != nil {return etag,e}
		if exists != 0 {continue}
		f,e := m.API.GetFile(ctx,m.Repo,m.Branch,p,"")
		if e != nil {failed=true;continue}
		s,e := parse(p,f.Content)
		if e != nil {failed=true;continue}
		if e=m.ingest(ctx,p,render(s,updates.SourceURL(m.Repo,m.Branch,p),m.Location));e != nil {return etag,e}
	}
	// Do not advance the directory ETag if any new file could not be read/validated.
	if failed {return etag,errors.New("one or more admission records could not be processed")}
	return d.ETag,nil
}

func (m *Monitor) drain(ctx context.Context) error {
	for i:=0;i<20 && m.Sender.Connected() && ctx.Err()==nil;i++ {
		var seq int64
		var id,text string
		e:=m.DB.QueryRowContext(ctx,"SELECT seq,message_id,text FROM admission_outbox WHERE scope=? ORDER BY seq LIMIT 1",m.scope()).Scan(&seq,&id,&text)
		if errors.Is(e,sql.ErrNoRows) {return nil}
		if e != nil {return e}
		sendCtx,cancel:=context.WithTimeout(ctx,45*time.Second)
		e=m.Sender.Send(sendCtx,text,id)
		cancel()
		if e!=nil {return e}
		if _,e=m.DB.ExecContext(ctx,"DELETE FROM admission_outbox WHERE seq=? AND scope=?",seq,m.scope());e!=nil {return e}
	}
	return nil
}

func (m *Monitor) Run(ctx context.Context) {
	var etag string
	interval:=m.Interval
	if interval<30*time.Second {interval=30*time.Second}
	for ctx.Err()==nil {
		delay:=interval
		// Fail closed if the repository is no longer private or credentials fail.
		if err:=m.API.RequirePrivate(ctx,m.Repo);err!=nil {
			if m.Logf!=nil {m.Logf("administrative admission monitor unavailable: %v",err)}
		} else {
			next,err:=m.poll(ctx,etag)
			if err!=nil {
				if m.Logf!=nil {m.Logf("admission poll failed: %v",err)}
				if githubapi.IsStatus(err,403)||githubapi.IsStatus(err,429){delay=max(delay,5*time.Minute)}
			} else {etag=next}
			if err=m.drain(ctx);err!=nil && m.Logf!=nil {m.Logf("admission delivery pending: %v",err)}
		}
		t:=time.NewTimer(delay)
		select {case <-ctx.Done(): t.Stop(); return;case <-t.C:}
	}
}

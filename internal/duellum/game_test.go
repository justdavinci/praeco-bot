package duellum

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/justdavinci/praeco-bot/internal/provocation"
	_ "github.com/mattn/go-sqlite3"
)

type fakeBank []provocation.Question
func(b fakeBank)Load(context.Context)([]provocation.Question,error){return b,nil}
type sentMessage struct{text,id string}
type fakeSender struct{mu sync.Mutex;n int;sent []sentMessage;fail bool}
func(f *fakeSender)Connected()bool{return true}
func(f *fakeSender)NewID()string{f.mu.Lock();defer f.mu.Unlock();f.n++;return fmt.Sprint(f.n)}
func(f *fakeSender)Send(_ context.Context,text,id string)error{f.mu.Lock();defer f.mu.Unlock();if f.fail{return fmt.Errorf("failed")};f.sent=append(f.sent,sentMessage{text,id});return nil}
var a=Player{[]string{"a@lid","a@phone"},"Alice"}
var b=Player{[]string{"b@lid"},"Bob"}

func fixture(t *testing.T)(*Game,*fakeSender,*time.Time){
	t.Helper()
	db,err:=sql.Open("sqlite3",":memory:");if err!=nil{t.Fatal(err)}
	db.SetMaxOpenConns(1);t.Cleanup(func(){db.Close()})
	st:=Store{DB:db,Scope:"test"};if err=st.Init();err!=nil{t.Fatal(err)}
	var bank fakeBank
	for i:=0;i<10;i++{bank=append(bank,provocation.Question{ID:fmt.Sprint(i+1),Discipline:"logica",Difficulty:"elementaris",Prompt:fmt.Sprintf("Questão %d\nA - Correta\nB - Incorreta\nC - Outra\nD - Errada\nE - Falsa",i+1),Answer:"Alternativa A.\nCorreta."})}
	s:=&fakeSender{};now:=time.Date(2026,12,29,12,0,0,0,time.UTC)
	g:=&Game{Store:st,Source:bank,Sender:s,Now:func()time.Time{return now}}
	return g,s,&now
}
func TestFiveRoundsAndExactOnce(t *testing.T){
	ctx:=context.Background();g,s,now:=fixture(t)
	if msg:=g.Start(ctx,"match-one","logica",a,b);msg!=""{t.Fatal(msg)}
	if g.Start(ctx,"other","logica",a,b)==""{t.Fatal("duplicate duel")}
	if g.Accept(ctx,a.IDs,true)==""{t.Fatal("challenger accepted own invitation")}
	if msg:=g.Accept(ctx,b.IDs,true);msg!=""{t.Fatal(msg)}
	for i:=0;i<Rounds;i++{
		code:=g.active.code
		if g.Answer("old","A",a.IDs,*now)||g.Answer(code,"A",[]string{"stranger"},*now){t.Fatal("wrong identity or round")}
		if !g.Answer(code,"A",[]string{"a@phone"},*now)||g.Answer(code,"B",a.IDs,*now)||!g.Answer(code,"B",b.IDs,*now){t.Fatal("first answer rule")}
		g.Tick(ctx)
	}
	if g.active!=nil||len(s.sent)!=7||!strings.Contains(s.sent[6].text,"Alice triunfou"){t.Fatalf("unexpected game end: %v",s.sent)}
	stats,err:=g.Store.Ranking(ctx,[]Player{a,b});if err!=nil||len(stats)!=2||stats[0].Wins!=1||stats[0].Rating!=1516||stats[1].Losses!=1||stats[1].Rating!=1484{t.Fatalf("unexpected ranking: %v %v",stats,err)}
	out,err:=g.Store.Complete(ctx,"match-one",1,0,5,"replayed");if err!=nil||out.A!=1516{t.Fatalf("settlement not idempotent: %v %v",out,err)}
	stats,_=g.Store.Ranking(ctx,[]Player{a,b});if stats[0].Wins!=1||stats[0].Rating!=1516{t.Fatal("double scoring")}
	if g.Start(ctx,"match-one","logica",a,b)==""{t.Fatal("replayed challenge ID opened a match")}
}
func TestTieBreakAndEmptyInvite(t *testing.T){
	ctx:=context.Background();g,s,now:=fixture(t)
	g.Start(ctx,"expired","logica",a,b);*now=now.Add(InviteTime);g.Tick(ctx)
	if g.active!=nil||!strings.Contains(s.sent[1].text,"expirado"){t.Fatal("invite did not expire")}
	g.Start(ctx,"tie","logica",a,b);g.Accept(ctx,b.IDs,true)
	for i:=0;i<Rounds+ExtraRounds;i++{
		code:=g.active.code
		if !g.Answer(code,"A",a.IDs,*now)||!g.Answer(code,"A",b.IDs,*now){t.Fatal("valid answer rejected")}
		g.Tick(ctx)
	}
	if g.active!=nil||!strings.Contains(s.sent[len(s.sent)-1].text,"AEQUALITAS"){t.Fatal("tie not bounded")}
	rank,_:=g.Store.Ranking(ctx,[]Player{a,b});if len(rank)!=2||rank[0].Draws!=1||rank[0].Rating!=1500{t.Fatal(rank)}
}
func TestConcurrentAnswersAndRetry(t *testing.T){
	ctx:=context.Background();g,s,now:=fixture(t)
	g.Start(ctx,"race","logica",a,b);s.fail=true;g.Accept(ctx,b.IDs,true)
	id,code:=g.active.pendingID,g.active.code
	if !g.active.deadline.IsZero()||g.Answer(code,"A",a.IDs,*now){t.Fatal("clock started before delivery")}
	s.fail=false;*now=now.Add(retryDelay);g.Tick(ctx)
	if s.sent[1].id!=id||!g.active.deadline.Equal(now.Add(AnswerTime)){t.Fatal("retry lost ID or time")}
	var wg sync.WaitGroup
	results:=make(chan bool,2)
	for i:=0;i<2;i++{wg.Add(1);go func(){defer wg.Done();results<-g.Answer(code,"A",a.IDs,*now)}()}
	wg.Wait();close(results);n:=0;for won:=range results{if won{n++}}
	if n!=1{t.Fatal("duplicate accepted")}
	*now=now.Add(AnswerTime);if g.Answer(code,"A",b.IDs,*now){t.Fatal("late answer accepted")}
	g.Tick(ctx)
	if g.active.score[0]!=1||g.active.round!=1{t.Fatal("timeout score")}
	if msg:=g.Concede(ctx,b.IDs);msg!=""{t.Fatal(msg)}
	rank,_:=g.Store.Ranking(ctx,[]Player{a,b});if len(rank)!=2||rank[0].Wins!=1{t.Fatal(rank)}
}
func TestPersistentReservationAndRestart(t *testing.T){
	ctx:=context.Background();g,_,_:=fixture(t)
	if err:=g.Store.Reserve(ctx,"a",a,b);err!=nil{t.Fatal(err)}
	if err:=g.Store.Reserve(ctx,"b",a,b);err==nil{t.Fatal("second durable reservation")}
	if err:=g.Store.Init();err!=nil{t.Fatal(err)}
	if _,err:=g.Store.Complete(ctx,"a",0,1,0,"restart");err==nil{t.Fatal("abandoned game awarded points")}
	if err:=g.Store.Reserve(ctx,"b",a,b);err!=nil{t.Fatal(err)}
	if err:=g.Store.Void(ctx,"b","test");err!=nil{t.Fatal(err)}
	if err:=g.Store.Reserve(ctx,"a",a,b);err==nil{t.Fatal("duplicate event accepted")}
	if err:=g.Store.Reserve(ctx,"self",a,Player{[]string{"a@phone"},"same"});err==nil{t.Fatal("alias self duel")}
}

func TestConcurrentResultDelivery(t *testing.T){
	ctx:=context.Background();g,s,_:=fixture(t)
	g.Start(ctx,"settle","logica",a,b);g.Accept(ctx,b.IDs,true)
	// Complete five turns, with the final pair of answers awaiting settlement.
	for i:=0;i<Rounds;i++{
		code:=g.active.code
		g.Answer(code,"A",a.IDs,time.Time{})
		g.Answer(code,"B",b.IDs,time.Time{})
		if i<Rounds-1{g.Tick(ctx)}
	}
	var wg sync.WaitGroup
	for i:=0;i<4;i++{wg.Add(1);go func(){defer wg.Done();g.Tick(ctx)}()}
	wg.Wait()
	if len(s.sent)!=7||g.active!=nil{t.Fatal("duplicate or missing result delivery")}
	rank,err:=g.Store.Ranking(ctx,[]Player{a,b})
	if err!=nil||len(rank)!=2||rank[0].Wins!=1||rank[0].Rating!=1516{t.Fatal(rank,err)}
}

func TestImplicitAnswerBindingAndReplay(t *testing.T){
	ctx:=context.Background();g,s,now:=fixture(t)
	g.Start(ctx,"implicit","logica",a,b);g.Accept(ctx,b.IDs,true)
	if strings.Contains(s.sent[1].text,g.active.code){t.Fatal("internal round token exposed")}
	first:=g.BindAnswer("","a",a.IDs,"evt-1",*now)
	if first==""||g.BindAnswer("","A",[]string{"stranger"},"x",*now)!=""{t.Fatal("binding failed or outsider accepted")}
	if !g.AnswerEvent(first,"A",a.IDs,*now,"evt-1"){t.Fatal("first answer rejected")}
	second:=g.BindAnswer("","B",b.IDs,"evt-2",*now)
	if !g.AnswerEvent(second,"B",b.IDs,*now,"evt-2"){t.Fatal("second answer rejected")}
	oldAt:=*now;*now=now.Add(2*time.Second);g.Tick(ctx)
	if g.BindAnswer("","A",a.IDs,"evt-1",*now)!=""{t.Fatal("replayed answer bound to new round")}
	if g.BindAnswer("","A",a.IDs,"delayed",oldAt)!=""{t.Fatal("delayed pre-round message accepted")}
	if g.AnswerEvent(first,"C",a.IDs,*now,"queued-before"){t.Fatal("old round token accepted after queue delay")}
	current:=g.BindAnswer("","D",a.IDs,"evt-3",*now)
	if current==""||current==first||!g.AnswerEvent(current,"D",a.IDs,*now,"evt-3"){t.Fatal("current answer rejected")}
}

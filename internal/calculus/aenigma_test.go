package calculus

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAenigmaBankAndShuffle(t *testing.T) {
	g,err:=NewAenigma(&fakeSender{connected:true})
	if err!=nil{t.Fatal(err)}
	if len(g.bank)!=50{t.Fatal("expected 50 approved questions",len(g.bank))}
	count:=map[Mode]int{}
	for _,q:=range g.bank {
		count[questionMode(q.Category)]++
		for range 20 {
			p,choices:=shuffledQuestion(q)
			i:=int(p.answer.Num().Int64())
			if choices[i]!=q.Options[q.Correct] || p.explanation!=q.Explanation {
				t.Fatal("shuffle changed correct answer",q.ID)
			}
			for _,opt:=range q.Options {
				n:=0;for _,c:=range choices{if c==opt{n++}}
				if n!=1{t.Fatal("invalid shuffled options",q.ID)}
			}
		}
	}
	for _,m:=range aenigmaCategories{if count[m]!=10{t.Fatal(m,count[m])}}
	seen:=map[string]bool{}
	for range 50 {
		q,ok:=g.chooseQuestion("","")
		if !ok || seen[q.ID]{t.Fatal("early repeat",q.ID)}
		g.asked[q.ID],seen[q.ID]=true,true
		g.lastQuestion=q.ID
	}
	q,ok:=g.chooseQuestion("","")
	if !ok||q.ID==g.lastQuestion{t.Fatal("cycle repeat")}
	if _,ok=g.chooseQuestion(Attention,Hard);ok{t.Fatal("invented a hard attention question")}
}

func TestAenigmaRoundExpiryAndIndependentStore(t *testing.T) {
	ctx:=context.Background()
	f:=&fakeSender{connected:true}
	g,err:=NewAenigma(f)
	if err!=nil{t.Fatal(err)}
	calcStore:=testStore(t,":memory:")
	g.Store=&Store{DB:calcStore.DB,Scope:"aenigma-test",Aenigma:true}
	if err=g.Store.Init();err!=nil{t.Fatal(err)}
	now:=time.Date(2027,1,1,12,0,0,0,time.UTC)
	g.now=func()time.Time{return now}
	if msg:=g.StartMode(ctx,Attention,Easy,[]string{"owner"});msg!=""{t.Fatal(msg)}
	r:=g.active
	if r.deadline.Sub(r.started)!=20*time.Second || !strings.Contains(f.messages[0].text,"!senig") {t.Fatal("wrong duration or command")}
	right:=fmt.Sprintf("%c",'A'+r.problem.answer.Num().Int64())
	wrong:=fmt.Sprintf("%c",'A'+(r.problem.answer.Num().Int64()+1)%4)
	now=now.Add(3*time.Second)
	if g.Answer(r.promptID,"42","A",[]string{"a"},now)||g.Answer("unrelated",right,"A",[]string{"a"},now){t.Fatal("invalid answer routed")}
	if !g.Answer(r.promptID,strings.ToLower(right),"A",[]string{"a","alias"},now)||g.Answer(r.promptID,wrong,"A",[]string{"alias"},now){t.Fatal("first answer or alias")}
	now=r.deadline.Add(-time.Second)
	release:=g.ReserveReply(r.promptID,wrong,now)
	if release==nil{t.Fatal("on-time reservation missing")}
	received:=now
	now=r.deadline.Add(time.Second)
	g.Tick(ctx)
	if len(f.messages)!=1||g.ReserveReply(r.promptID,right,now)!=nil{t.Fatal("late answer or premature result")}
	if !g.Answer(r.promptID,wrong,"B",[]string{"b"},received){t.Fatal("on-time queued answer lost")}
	release()
	f.fail=true
	g.Tick(ctx)
	if !r.scored||!r.closed||g.active==nil{t.Fatal("must grade before delivery")}
	if msg:=g.StartMode(ctx,"","",nil);!strings.Contains(msg,"terminou"){t.Fatal(msg)}
	f.fail=false
	now=now.Add(15*time.Second)
	g.Tick(ctx)
	g.Tick(ctx)
	if len(f.messages)!=2 || !strings.Contains(f.messages[1].text,"AENIGMA — TEMPUS EXPLETUM") ||
		!strings.Contains(f.messages[1].text,correctAnswer(r)) || !strings.Contains(f.messages[1].text,"Tiro Aenigmatum") ||
		!strings.Contains(f.messages[1].text,"Erraram (1)") || g.active!=nil {t.Fatal(f.messages)}
	player:=Player{IDs:[]string{"alias"},Name:"A"}
	st,err:=g.Store.Profile(ctx,player)
	want,_,_:=grade(Attention,Easy,true,3*time.Second)
	if err!=nil||st.Correct!=1||st.Points!=want||st.ByMode[Attention]!=1{t.Fatal(st,err)}
	other,err:=calcStore.Profile(ctx,player)
	if err!=nil||other.Correct!=0||other.Points!=0{t.Fatal("cross-game scoring",other,err)}
	rank,err:=g.Store.Ranking(ctx,[]Player{player})
	if err!=nil||!strings.Contains(rank,"AENIGMA")||!strings.Contains(rank,"1 ✅"){t.Fatal(rank,err)}
}

type acknowledgedSender struct {
	*fakeSender
	ack time.Time
	err error
}
func (s *acknowledgedSender) SendTimed(ctx context.Context,text,id string)(time.Time,error) {
	if err:=s.fakeSender.Send(ctx,text,id);err!=nil{return time.Time{},err}
	return s.ack,s.err
}

func TestCountdownUsesAcknowledgementAndEarlySolveDrains(t *testing.T) {
	ctx:=context.Background()
	now:=time.Date(2027,1,1,12,0,4,0,time.UTC)
	f:=&acknowledgedSender{fakeSender:&fakeSender{connected:true},ack:now.Add(-4*time.Second),err:errors.New("simulated bookkeeping failure")}
	g,err:=NewAenigma(f)
	if err!=nil{t.Fatal(err)}
	g.now=func()time.Time{return now}
	if msg:=g.StartMode(ctx,Kinship,"",[]string{"owner"});msg!=""{t.Fatal(msg)}
	r:=g.active
	if !r.started.Equal(f.ack)||r.deadline.Sub(r.started)!=30*time.Second{t.Fatal("wrong acknowledged clock")}
	correct:=fmt.Sprintf("%c",'A'+r.problem.answer.Num().Int64())
	received:=now.Add(-time.Second)
	release:=g.ReserveReply(r.promptID,correct,received)
	if release==nil{t.Fatal("reservation")}
	if msg:=g.Solve(ctx,[]string{"outsider"},false);msg==""{t.Fatal("unauthorized solve")}
	if msg:=g.Solve(ctx,[]string{"owner"},false);msg!=""{t.Fatal(msg)}
	if len(f.messages)!=1 || g.ReserveReply(r.promptID,correct,now)!=nil{t.Fatal("early solve admitted late answer or discarded queued answer")}
	if !g.Answer(r.promptID,correct,"A",[]string{"a"},received){t.Fatal("reserved answer lost")}
	release()
	g.Tick(ctx)
	if len(f.messages)!=2 || !strings.Contains(f.messages[1].text,"AENIGMA — SOLUTIO")||
		!strings.Contains(f.messages[1].text,"3,0s"){t.Fatal(f.messages)}
}

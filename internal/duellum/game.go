package duellum

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/justdavinci/praeco-bot/internal/provocation"
)

const InviteTime = time.Minute
const AnswerTime = 30*time.Second
const retryDelay = 15*time.Second

type Sender interface {
	Connected() bool
	NewID() string
	Send(context.Context,string,string) error
}

type phase uint8
const (
	invited phase=iota
	playing
	settling
	finished
)

type matchState struct {
	id,discipline string
	players [2]Player
	questions []provocation.Question
	phase phase
	round int
	score [2]int
	answers [2]string
	answeredEvents map[string]struct{} // deduplicate WhatsApp events across rounds
	submissions int
	code string
	deadline time.Time
	pendingID,pendingText string
	sending bool
	retryAt time.Time
	winner int
	void bool
	reason,summary string
}

type Game struct {
	Store Store
	Source provocation.Source
	Sender Sender
	Now func()time.Time
	Logf func(string,...any)
	mu sync.Mutex
	running atomic.Bool
	active *matchState
}

func(g *Game) now()time.Time{if g.Now!=nil{return g.Now()};return time.Now()}

func playerIndex(r *matchState,ids []string)int{
	idx:=-1
	for i,p:=range r.players{if same(p.IDs,ids){if idx!=-1{return -1};idx=i}}
	return idx
}
func clone(p Player)Player{return Player{IDs:append([]string(nil),p.IDs...),Name:cleanName(p.Name)}}
func(g *Game) enqueue(r *matchState,text string){
	r.pendingID=g.Sender.NewID();r.pendingText=text;r.deadline=time.Time{};r.retryAt=time.Time{}
}

func(g *Game) Start(ctx context.Context,id,discipline string,a,b Player)string{
	if id==""||len(aliases(a.IDs))==0||len(aliases(b.IDs))==0||same(a.IDs,b.IDs){return "Escolha outro membro verificado."}
	g.mu.Lock()
	if g.active!=nil{g.mu.Unlock();return "⚔️ Já existe um Duellum em andamento. Use !$duellum status."}
	all,err:=g.Source.Load(ctx)
	if err!=nil{g.mu.Unlock();g.log("duel bank unavailable: %v",err);return "Banco privado de duelos indisponível."}
	questions,err:=choose(all,discipline)
	if err!=nil{g.mu.Unlock();return err.Error()}
	a,b=clone(a),clone(b)
	if err=g.Store.Reserve(ctx,id,a,b);err!=nil{g.mu.Unlock();g.log("duel reservation failed: %v",err);return "Não foi possível abrir outro Duellum. A solicitação pode já estar registrada."}
	r:=&matchState{id:id,discipline:discipline,players:[2]Player{a,b},questions:questions,phase:invited,winner:-1}
	g.active=r
	g.enqueue(r,fmt.Sprintf("⚔️ *CERTAMEN — DUELLUM INTELLECTUALE*\n\n*Desafiante:* %s\n*Desafiado:* %s\n*Disciplina:* %s\n*Rodadas:* %d\n\n%s, aceitas o desafio?\n*!$duellum accepto* ou *!$duellum recuso*\n⏳ Prazo: 60 segundos.",a.Name,b.Name,disciplineName(r),Rounds,b.Name))
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

func disciplineName(r *matchState)string{if r.discipline==""{return "Mista"};return r.questions[0].DisciplineLabel()}

func(g *Game) Accept(ctx context.Context,ids []string,accept bool)string{
	g.mu.Lock()
	r:=g.active
	if r==nil||r.phase!=invited{g.mu.Unlock();return "Não há convite pendente."}
	if playerIndex(r,ids)!=1{g.mu.Unlock();return "🔒 Somente o membro desafiado pode aceitar ou recusar."}
	if r.deadline.IsZero()||!g.now().Before(r.deadline){g.mu.Unlock();return "O convite ainda não foi enviado ou expirou."}
	if accept{r.phase=playing;g.prompt(r,"")}else{g.settle(r,-1,true,"Convite recusado.","")}
	g.mu.Unlock()
	g.Tick(ctx)
	return ""
}

func(g *Game) prompt(r *matchState,previous string){
	q:=r.questions[r.round]
	r.answers=[2]string{}
	r.code=strings.ToUpper(r.id[:min(len(r.id),12)])+fmt.Sprintf("-%d",r.round+1)
	n:=fmt.Sprintf("%d/%d",r.round+1,Rounds)
	if r.round>=Rounds{n=fmt.Sprintf("DESEMPATE %d/%d",r.round-Rounds+1,ExtraRounds)}
	g.enqueue(r,fmt.Sprintf("⚔️ *DUELLUM — %s*\n\n%s*Disciplina:* %s\n\n%s\n\n*Respostas somente no privado do Praeco:*\nEnvie apenas *A*, *B*, *C*, *D* ou *E*.\n(A primeira resposta válida é definitiva.)\n⏳ 30 segundos após o envio.",n,previous,q.DisciplineLabel(),q.Prompt))
}

// BindAnswer captures the active round before the WhatsApp event is queued.
// An empty code means the member is replying to the current round. The
// optional legacy code remains supported; it is never printed again.
func (g *Game) BindAnswer(code, letter string, ids []string, event string, sentAt time.Time) string {
	if provocation.Letter(letter) == "" { return "" }
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.active
	if r == nil || r.phase != playing || r.deadline.IsZero() || !g.now().Before(r.deadline) || (code != "" && !strings.EqualFold(code,r.code)) { return "" }
	// WhatsApp's timestamp is second-resolution. Reject older messages;
	// the precise receipt timestamp and captured token are checked on commit.
	if !sentAt.IsZero() && sentAt.Before(r.deadline.Add(-AnswerTime).Truncate(time.Second)) { return "" }
	if _, seen := r.answeredEvents[event]; event != "" && seen { return "" }
	i := playerIndex(r, ids)
	if i < 0 || r.answers[i] != "" { return "" }
	return r.code
}

func (g *Game) AcceptsAnswer(code, letter string, ids []string) bool {
	return code != "" && g.BindAnswer(code,letter,ids,"",time.Time{}) != ""
}

// Answer preserves the round-specific API for existing callers and tests.
func (g *Game) Answer(code,letter string,ids []string,received time.Time) bool {
	return g.AnswerEvent(code,letter,ids,received,"")
}

// AnswerEvent requires the captured round token, current verified identity,
// first submission and deadline. Replayed event IDs cannot answer a later round.
func (g *Game) AnswerEvent(code,letter string,ids []string,received time.Time,event string) bool {
	letter=provocation.Letter(letter)
	g.mu.Lock();defer g.mu.Unlock()
	r:=g.active
	if r==nil||r.phase!=playing||r.deadline.IsZero()||!strings.EqualFold(code,r.code)||letter==""{return false}
	i:=playerIndex(r,ids)
	now:=g.now();if received.IsZero(){received=now}
	if i<0||r.answers[i]!=""||received.Before(r.deadline.Add(-AnswerTime))||!received.Before(r.deadline)||!now.Before(r.deadline){return false}
	if event!="" {
		if _,seen:=r.answeredEvents[event];seen{return false}
		if r.answeredEvents==nil{r.answeredEvents=make(map[string]struct{})}
		r.answeredEvents[event]=struct{}{}
	}
	r.answers[i]=letter;r.submissions++
	return true
}

func(g *Game) Concede(ctx context.Context,ids []string)string{
	g.mu.Lock()
	r:=g.active
	if r==nil{g.mu.Unlock();return "Não há Duellum em andamento."}
	i:=playerIndex(r,ids)
	if i<0{g.mu.Unlock();return "🔒 Somente os duelistas podem desistir."}
	if r.pendingID!=""||r.phase==settling||r.phase==finished{g.mu.Unlock();return "Aguarde a entrega da mensagem vigente."}
	if r.phase==invited{g.settle(r,-1,true,"Convite cancelado.","")}else{g.settle(r,1-i,false,fmt.Sprintf("%s concedeu o duelo.",r.players[i].Name),"")}
	g.mu.Unlock();g.Tick(ctx);return ""
}

func(g *Game) Status()string{
	g.mu.Lock();defer g.mu.Unlock()
	r:=g.active
	if r==nil{return "Não há Duellum em andamento."}
	msg:=fmt.Sprintf("⚔️ *DUELLUM — STATUS*\n\n%s × %s\nDisciplina: %s\nPlacar: %d — %d",r.players[0].Name,r.players[1].Name,disciplineName(r),r.score[0],r.score[1])
	switch r.phase{case invited:msg+="\nAguardando aceitação.";case playing:msg+=fmt.Sprintf("\nRodada %d",r.round+1);default:return msg+"\nAguardando publicação do resultado."}
	if r.deadline.IsZero(){return msg+"\nAguardando envio."}
	return msg+fmt.Sprintf("\nTempo restante: %s",max(0,r.deadline.Sub(g.now()).Round(time.Second)))
}

func(g *Game) settle(r *matchState,winner int,void bool,reason,summary string){
	r.phase=settling;r.winner=winner;r.void=void;r.reason=reason;r.summary=summary;r.deadline=time.Time{};r.retryAt=time.Time{}
}

func(g *Game) advance(r *matchState){
	q:=r.questions[r.round];key:=grade(q)
	var choices [2]string
	for i,l:=range r.answers{
		if l==key{r.score[i]++}
		if l==""{choices[i]="sem resposta"}else{choices[i]=l}
	}
	summary:=fmt.Sprintf("*Rodada anterior:* %s\n%s: %s · %s: %s\n*Placar:* %d — %d\n\n",q.Answer,r.players[0].Name,choices[0],r.players[1].Name,choices[1],r.score[0],r.score[1])
	r.round++
	if r.round>=Rounds&&(r.score[0]!=r.score[1]||r.round==len(r.questions)){
		w:=-1
		if r.score[0]>r.score[1]{w=0}else if r.score[1]>r.score[0]{w=1}
		if r.submissions==0{g.settle(r,-1,true,"Nenhum duelista respondeu.",summary)}else{g.settle(r,w,false,"Duelo concluído.",summary)}
		return
	}
	g.prompt(r,summary)
}

func(g *Game) result(ctx context.Context,r *matchState)(string,error){
	head:="📜 *DUELLUM — FINIS*\n\n"+r.summary
	if r.void {if err:=g.Store.Void(ctx,r.id,r.reason);err!=nil{return "",err};return head+r.reason+" Nenhuma alteração no Elo.",nil}
	o,err:=g.Store.Complete(ctx,r.id,r.winner,r.score[0],r.score[1],r.reason)
	if err!=nil{return "",err}
	title:="🤝 *DUELLUM — AEQUALITAS*"
	winner:="Empate."
	if r.winner>=0{title="🏆 *DUELLUM — VICTORIA*";winner=r.players[r.winner].Name+" triunfou!"}
	return fmt.Sprintf("%s\n\n%s*%s:* %d · Elo %d (%+d)\n*%s:* %d · Elo %d (%+d)\n\n%s\n%s",title,r.summary,r.players[0].Name,r.score[0],o.A,o.Delta,r.players[1].Name,r.score[1],o.B,-o.Delta,r.reason,winner),nil
}

func(g *Game) log(format string,args ...any){if g.Logf!=nil{g.Logf(format,args...)}}

// One timer and one outbox per singleton. A message ID stays stable through
// retries; the existing guarded transport independently deduplicates sends.
func(g *Game) Tick(ctx context.Context){
	g.mu.Lock()
	r:=g.active
	now:=g.now()
	if r==nil||r.sending||now.Before(r.retryAt){g.mu.Unlock();return}
	if r.pendingID==""&&!r.deadline.IsZero(){
		if r.phase==invited&&!now.Before(r.deadline){g.settle(r,-1,true,"Convite expirado.","")}
		if r.phase==playing&&(!now.Before(r.deadline)||(r.answers[0]!=""&&r.answers[1]!="")){g.advance(r)}
	}
	if r.phase==settling{
		msg,err:=g.result(ctx,r)
		if err!=nil{r.retryAt=now.Add(retryDelay);g.mu.Unlock();g.log("duel settlement deferred: %v",err);return}
		r.phase=finished;g.enqueue(r,msg)
	}
	if r.pendingID==""{g.mu.Unlock();return}
	r.sending=true
	id,msg:=r.pendingID,r.pendingText
	g.mu.Unlock()
	var err error
	if g.Sender.Connected(){err=g.Sender.Send(ctx,msg,id)}else{err=fmt.Errorf("WhatsApp unavailable")}
	g.mu.Lock()
	r.sending=false
	if err!=nil{r.retryAt=g.now().Add(retryDelay);g.mu.Unlock();g.log("duel delivery deferred: %v",err);return}
	r.pendingID,r.pendingText="",""
	r.retryAt=time.Time{}
	switch r.phase{case invited:r.deadline=g.now().Add(InviteTime);case playing:r.deadline=g.now().Add(AnswerTime);case finished:g.active=nil}
	g.mu.Unlock()
}

func(g *Game) Run(ctx context.Context){
	if !g.running.CompareAndSwap(false,true){return}
	defer g.running.Store(false)
	ticker:=time.NewTicker(time.Second);defer ticker.Stop()
	for{select{case <-ctx.Done():return;case <-ticker.C:c,cancel:=context.WithTimeout(ctx,time.Minute);g.Tick(c);cancel()}}
}

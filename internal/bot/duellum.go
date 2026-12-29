package bot

import (
	"context"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/duellum"
	"github.com/justdavinci/praeco-bot/internal/updates"
)

const DuellumCommand="!$duellum"
const duellumHelp="⚔️ *DUELLUM — COMANDOS*\n\n!$duellum @membro [disciplina] — desafiar. Disciplinas: logica, grammatica, rhetorica, philosophia, poetica, mathematica, curiositates ou mista.\n!$duellum accepto — aceitar.\n!$duellum recuso — recusar.\n!$duellum concedo — desistir.\n!$duellum status — placar.\n!$duellum ranking — campeonato e distinções.\n\n5 rodadas; 30 segundos para cada resposta privada. Empates têm até 3 desempates. Use o código exibido na pergunta no privado do bot. A primeira resposta válida é registrada silenciosamente e revelada ao fim da rodada."

func duelPlayer(p Participant,name string)duellum.Player{
	if name==""{name=p.Name}
	return duellum.Player{IDs:p.IDs,Name:name}
}

func(h *Handler) handleDuellum(ctx context.Context,args,event,name string,m Message,actor Participant,ps []Participant,reply func(string,string)){
	if h.RedirectChallenges{
		reply("⚔️ O Duellum acontece exclusivamente no grupo Certamen. Use este comando lá.","");return
	}
	if h.Duellum==nil{reply("Duellum indisponível.","");return}
	var msg string
	switch strings.ToLower(strings.TrimSpace(args)){
	case "accepto":msg=h.Duellum.Accept(ctx,actor.IDs,true)
	case "recuso":msg=h.Duellum.Accept(ctx,actor.IDs,false)
	case "concedo":msg=h.Duellum.Concede(ctx,actor.IDs)
	case "status":msg=h.Duellum.Status()
	case "ranking":
		roster:=make([]duellum.Player,0,len(ps))
		for _,p:=range ps{roster=append(roster,duelPlayer(p,p.Name))}
		stats,err:=h.Duellum.Store.Ranking(ctx,roster)
		if err!=nil{msg="Classificação de duelos indisponível.";break}
		for _,page:=range updates.Split(duellum.RankingText(stats),2800){reply(page,"")}
		return
	default:
		fields:=strings.Fields(args)
		if len(fields)==0||len(fields)>2||!strings.HasPrefix(fields[0],"@")||len(m.Mentioned)!=1{msg=duellumHelp;break}
		target,ok:=match(m.Mentioned,ps)
		if !ok||matches(actor.IDs,target){msg="Marque exatamente outro membro atual do grupo.";break}
		raw:=""
		if len(fields)==2{raw=fields[1]}
		d,err:=duellum.Discipline(raw)
		if err!=nil{msg=duellumHelp;break}
		msg=h.Duellum.Start(ctx,event,d,duelPlayer(actor,name),duelPlayer(target,target.Name))
	}
	if msg!=""{reply(msg,"")}
}

// This route uses the Certamen roster rather than the administrative group,
// allowing ordinary verified duelists to submit private answers.
func(h *PrivateHandler) handleDuelAnswer(ctx context.Context,m Message,args string){
	if h.Duellum==nil||h.DuelAPI==nil{return}
	fields:=strings.Fields(args)
	if len(fields)!=2||!h.Duellum.AcceptsAnswer(fields[0],fields[1],m.SenderIDs){return}
	ps,err:=h.DuelAPI.Participants(ctx)
	if err!=nil{return}
	actor,ok:=match(m.SenderIDs,ps)
	if !ok||!matches([]string{m.Chat},actor){return}
	if a,ok:=h.DuelAPI.(interface{AdmitAnswer(context.Context)bool});ok&&!a.AdmitAnswer(ctx){return}
	h.Duellum.Answer(fields[0],fields[1],actor.IDs,m.ReceivedAt)
}

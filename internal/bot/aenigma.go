package bot

import (
	"context"
	"strings"
	"time"

	"github.com/justdavinci/praeco-bot/internal/calculus"
)

const (
	AenigmaCommand = "!$enig"
	AenigmaSolutionCommand = "!senig"
)

const aenigmaHelp = "🧩 *AENIGMA — COMANDOS*\n\n*!$enig* — Questão aleatória (todas as dificuldades).\n*!$enig logica* — Dedução lógica (60s).\n*!$enig verdade* — Verdadeiros e mentirosos (60s).\n*!$enig silogismos* — Silogismos (45s).\n*!$enig parentesco* — Parentesco (30s).\n*!$enig atencao* — Atenção e interpretação (20s).\n\nAcrescente *facil*, *medio* ou *dificil* para filtrar (ex.: !$enig verdade dificil). Nem toda categoria possui todos os níveis inicialmente.\n*!senig* — Encerrar (solicitante, administrador ou Monarca).\n*!$enig perfil* — Seu desempenho.\n*!$enig ranking* — Classificação.\n*!$enig conquistas* — Distinções e regras.\n\nResponda citando o desafio com A, B, C ou D. As alternativas são embaralhadas; somente a primeira resposta válida conta."

func (h *Handler) acceptsAenigmaReply(quote,text string,received time.Time) bool {
	return !h.RedirectChallenges && h.Aenigma!=nil && h.Aenigma.AcceptsReply(quote,text,received)
}
func (h *Handler) reserveAenigmaReply(quote,text string,received time.Time) func() {
	if h.RedirectChallenges || h.Aenigma==nil{return nil}
	return h.Aenigma.ReserveReply(quote,text,received)
}

func aenigmaOptions(args string) (calculus.Mode,calculus.Difficulty,bool) {
	var mode calculus.Mode
	var level calculus.Difficulty
	for _,word:=range strings.Fields(strings.ToLower(args)) {
		var m calculus.Mode
		var l calculus.Difficulty
		switch word {
		case "logica","lógica","deducao","dedução": m=calculus.Deduction
		case "verdade","mentirosos": m=calculus.Truth
		case "silogismo","silogismos": m=calculus.Syllogisms
		case "parentesco","familia","família": m=calculus.Kinship
		case "atencao","atenção","interpretacao","interpretação": m=calculus.Attention
		case "facil","fácil": l=calculus.Easy
		case "medio","médio": l=calculus.Medium
		case "dificil","difícil": l=calculus.Hard
		default:return "","",false
		}
		if m!="" {if mode!=""{return "","",false};mode=m}
		if l!="" {if level!=""{return "","",false};level=l}
	}
	return mode,level,true
}

func (h *Handler) handleAenigma(ctx context.Context,args string,actor Participant,ps []Participant,reply func(string,string)) {
	if h.RedirectChallenges {reply("⚔️ O Aenigma acontece exclusivamente no grupo Certamen. Use este comando lá.","");return}
	if h.Aenigma==nil {reply("Aenigma indisponível.","");return}
	var msg string
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "conquistas","honores": msg=calculus.AenigmaHonorsText()
	case "perfil","persona":
		if h.Aenigma.Store==nil {msg="Perfil do Aenigma indisponível."} else if st,err:=h.Aenigma.Store.Profile(ctx,calculus.Player{IDs:actor.IDs,Name:actor.Name});err!=nil {
			msg="Não foi possível consultar seu perfil."
		} else {msg=st.AenigmaProfile()}
	case "ranking","classificatio":
		if h.Aenigma.Store==nil {msg="Classificação do Aenigma indisponível."} else {
			players:=make([]calculus.Player,0,len(ps))
			for _,p:=range ps {players=append(players,calculus.Player{IDs:p.IDs,Name:p.Name})}
			ranking,err:=h.Aenigma.Store.Ranking(ctx,players)
			if err!=nil {msg="Não foi possível consultar a classificação."} else {msg=ranking}
		}
	case "solutio","resolutio":
		privileged:=actor.Admin
		if !privileged && h.Governance!=nil {
			if g,err:=h.Governance.Read(ctx,"");err==nil {
				monarch,ok:=match(g.MonarchIDs(),ps)
				privileged=ok && monarch.Primary!="" && monarch.Primary==actor.Primary
			}
		}
		msg=h.Aenigma.Solve(ctx,actor.IDs,privileged)
	default:
		mode,level,ok:=aenigmaOptions(args)
		if !ok {msg=aenigmaHelp} else {msg=h.Aenigma.StartMode(ctx,mode,level,actor.IDs)}
	}
	if msg!="" {reply(msg,"")}
}

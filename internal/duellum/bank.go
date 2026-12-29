package duellum

import (
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/provocation"
)

const Rounds = 5
const ExtraRounds = 3

func Discipline(input string) (string,error) {
	input=strings.TrimSpace(input)
	if input=="" || strings.EqualFold(input,"mista") { return "",nil }
	if len(strings.Fields(input))!=1 {return "",fmt.Errorf("escolha uma disciplina")}
	f,err:=provocation.ParseFilter(input)
	if err!=nil || f.Discipline=="" || f.Difficulty!="" || f.Category!="" {return "",fmt.Errorf("disciplina inválida")}
	return f.Discipline,nil
}

func grade(q provocation.Question) string {
	lines:=strings.Split(strings.TrimSpace(q.Prompt),"\n")
	if len(lines)<6{return ""}
	for i,line:=range lines[len(lines)-5:]{
		p:=string(rune('A'+i))+" - "
		if !strings.HasPrefix(line,p)||strings.TrimSpace(strings.TrimPrefix(line,p))==""{return ""}
	}
	first,_,_:=strings.Cut(strings.TrimSpace(q.Answer),"\n")
	k,ok:=strings.CutPrefix(first,"Alternativa ")
	if !ok||!strings.HasSuffix(k,"."){return ""}
	return provocation.Letter(strings.TrimSuffix(k,"."))
}

func choose(all []provocation.Question,discipline string) ([]provocation.Question,error) {
	var eligible []provocation.Question
	seen:=map[string]bool{}
	for _,q:=range all{
		key:=strings.ToLower(strings.Join(strings.Fields(q.Prompt)," "))
		if (discipline!=""&&q.Discipline!=discipline)||grade(q)==""||seen[q.ID]||seen[key]{continue}
		seen[q.ID]=true;seen[key]=true
		eligible=append(eligible,q)
	}
	if len(eligible)<Rounds+ExtraRounds{return nil,fmt.Errorf("banco insuficiente para esta disciplina (mínimo %d)",Rounds+ExtraRounds)}
	rand.Shuffle(len(eligible),func(i,j int){eligible[i],eligible[j]=eligible[j],eligible[i]})
	return append([]provocation.Question(nil),eligible[:Rounds+ExtraRounds]...),nil
}

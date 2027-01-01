package calculus

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"strings"
	"time"
)

const (
	Deduction Mode = "Dedução lógica"
	Truth Mode = "Verdadeiros e mentirosos"
	Syllogisms Mode = "Silogismos"
	Kinship Mode = "Parentesco"
	Attention Mode = "Atenção e interpretação"
)

var aenigmaCategories = []Mode{Deduction,Truth,Syllogisms,Kinship,Attention}

//go:embed aenigma.json
var aenigmaJSON []byte

type question struct {
	ID, Category, Difficulty, Prompt, Explanation string
	Options []string
	Correct int
}

func questionMode(key string) Mode {
	switch key {
	case "deducao": return Deduction
	case "verdade": return Truth
	case "silogismos": return Syllogisms
	case "parentesco": return Kinship
	case "atencao": return Attention
	}
	return ""
}

func questionLevel(key string) Difficulty {
	switch key {
	case "facil": return Easy
	case "medio": return Medium
	case "dificil": return Hard
	}
	return ""
}

func aenigmaDuration(mode Mode) time.Duration {
	switch mode {
	case Syllogisms: return 45*time.Second
	case Kinship: return 30*time.Second
	case Attention: return 20*time.Second
	default: return time.Minute
	}
}

func aenigmaMode(mode Mode) bool {
	for _,m:=range aenigmaCategories {if m==mode{return true}}
	return false
}

func loadAenigma() ([]question,error) {
	var bank []question
	if err:=json.Unmarshal(aenigmaJSON,&bank);err!=nil{return nil,err}
	seen:=map[string]bool{}
	counts:=map[Mode]int{}
	for _,q:=range bank {
		mode:=questionMode(q.Category)
		if q.ID=="" || seen[q.ID] || mode=="" || questionLevel(q.Difficulty)=="" ||
			strings.TrimSpace(q.Prompt)=="" || strings.TrimSpace(q.Explanation)=="" ||
			len(q.Options)!=4 || q.Correct<0 || q.Correct>=len(q.Options) {
			return nil,fmt.Errorf("invalid Aenigma question %q",q.ID)
		}
		options:=map[string]bool{}
		for _,o:=range q.Options {
			o=strings.ToLower(strings.TrimSpace(o))
			if o=="" || options[o] {return nil,fmt.Errorf("duplicate or empty option in %q",q.ID)}
			options[o]=true
		}
		seen[q.ID]=true
		counts[mode]++
	}
	for _,m:=range aenigmaCategories {if counts[m]==0{return nil,fmt.Errorf("no Aenigma questions for %s",m)}}
	return bank,nil
}

// NewAenigma reuses the timed round engine but owns an independent active
// round, question rotation, and (when configured) scoring scope.
func NewAenigma(sender Sender) (*Game,error) {
	bank,err:=loadAenigma()
	if err!=nil{return nil,err}
	g:=New(sender)
	g.bank,g.asked=bank,map[string]bool{}
	return g,nil
}

func (g *Game) label() string {
	if g.bank!=nil{return "AENIGMA"}
	return "CALCULUS"
}

func (r *round) label() string {
	if len(r.options)>0{return "AENIGMA"}
	return "CALCULUS"
}

func (g *Game) chooseQuestion(mode Mode,level Difficulty) (question,bool) {
	var eligible,unseen []question
	for _,q:=range g.bank {
		if (mode!="" && mode!=questionMode(q.Category)) || (level!="" && level!=questionLevel(q.Difficulty)){continue}
		eligible=append(eligible,q)
		if !g.asked[q.ID]{unseen=append(unseen,q)}
	}
	if len(eligible)==0{return question{},false}
	if len(unseen)==0 {
		for _,q:=range eligible {delete(g.asked,q.ID);if q.ID!=g.lastQuestion{unseen=append(unseen,q)}}
		if len(unseen)==0 {unseen=eligible}
	}
	return unseen[rand.IntN(len(unseen))],true
}

func shuffledQuestion(q question) (problem,[]string) {
	order:=rand.Perm(len(q.Options))
	options:=make([]string,len(order))
	correct:=0
	for i,j:=range order {
		options[i]=q.Options[j]
		if j==q.Correct{correct=i}
	}
	return integerProblem(q.Prompt,correct,q.Explanation),options
}

// Numeric responses belong to Calculus; Aenigma accepts exactly A, B, C, D,
// case insensitive. The answer must cite the message of that particular round.
func (g *Game) parse(text string) (*big.Rat,bool) {
	if g.bank==nil{return parseAnswer(text)}
	letter:=strings.ToUpper(strings.TrimSpace(text))
	if len(letter)!=1 || letter[0]<'A' || letter[0]>'D'{return nil,false}
	return big.NewRat(int64(letter[0]-'A'),1),true
}

func aenigmaPrompt(r *round) string {
	var b strings.Builder
	fmt.Fprintf(&b,"🧩 *CERTAMEN — AENIGMA*\n\n*Categoria:* %s\n*Dificuldade:* %s\n\n",r.mode,r.level)
	if r.mode==Truth {b.WriteString("Cada habitante sempre diz a verdade ou sempre mente.\n\n")}
	if r.mode==Syllogisms {b.WriteString("Considere as premissas verdadeiras, independentemente da realidade.\n\n")}
	b.WriteString(r.problem.expression)
	for i,option:=range r.options {fmt.Fprintf(&b,"\n\n*%c)* %s",'A'+i,option)}
	fmt.Fprintf(&b,"\n\nResponda citando esta mensagem com A, B, C ou D. Só a primeira resposta válida conta. A solução e os tempos serão revelados ao final. O solicitante, administrador ou Monarca pode encerrar com *!senig*.\n⏳ Tempo: %ds.",int(aenigmaDuration(r.mode).Seconds()))
	return b.String()
}

func correctAnswer(r *round) string {
	if len(r.options)==0{return r.problem.answer.RatString()}
	i:=int(r.problem.answer.Num().Int64())
	return fmt.Sprintf("%c) %s",'A'+i,r.options[i])
}

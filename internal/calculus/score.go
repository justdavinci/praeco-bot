package calculus

import (
	"fmt"
	"strings"
	"time"
)

func basePoints(level Difficulty) int {
	switch level {
	case Easy: return 60
	case Hard: return 150
	default: return 100
	}
}

func speedTarget(mode Mode, level Difficulty) time.Duration {
	if aenigmaMode(mode) {return aenigmaDuration(mode)}
	i := 1
	if level == Easy { i = 0 } else if level == Hard { i = 2 }
	targets := [3]int{15,25,40}
	switch mode {
	case Fractions, Sequences: targets = [3]int{20,30,45}
	case Riddles: targets = [3]int{30,45,60}
	}
	return time.Duration(targets[i])*time.Second
}

// No bonus for an incorrect answer. The time bonus is independent of group
// size, linear, capped at half the base, and normalized by challenge type.
func grade(mode Mode, level Difficulty, correct bool, elapsed time.Duration) (points, bonus int, rapid bool) {
	base := basePoints(level)
	if !correct { return -base/4,0,false }
	target := speedTarget(mode,level)
	elapsed = max(0,elapsed)
	bonus = int(int64(base/2)*int64(max(0,target-elapsed))/int64(target))
	return base+bonus,bonus,elapsed<=target/2
}

type Stats struct {
	Name string
	Points, Correct, Wrong, Rapid, HardCorrect, Streak, BestStreak int
	ByMode map[Mode]int
	CorrectMillis, BestMillis int64
}

func (s *Stats) add(mode Mode, level Difficulty, correct, rapid bool, ms int64, points int) {
	s.Points += points
	if !correct { s.Wrong++; s.Streak=0; return }
	s.Correct++
	if s.ByMode==nil { s.ByMode=map[Mode]int{} }
	s.ByMode[mode]++
	s.CorrectMillis+=ms
	if s.Correct==1 || ms<s.BestMillis { s.BestMillis=ms }
	s.Streak++
	s.BestStreak=max(s.BestStreak,s.Streak)
	if rapid { s.Rapid++ }
	if level==Hard { s.HardCorrect++ }
}

type honor struct {
	title, condition string
	earned func(Stats) bool
}

var honors = []honor{
	{"Tiro Calculi","1 acerto",func(s Stats)bool{return s.Correct>=1}},
	{"Discipulus","10 acertos",func(s Stats)bool{return s.Correct>=10}},
	{"Calculator","50 acertos",func(s Stats)bool{return s.Correct>=50}},
	{"Magister Calculi","150 acertos",func(s Stats)bool{return s.Correct>=150}},
	{"Velox","5 acertos rápidos",func(s Stats)bool{return s.Rapid>=5}},
	{"Fulmen","25 acertos rápidos",func(s Stats)bool{return s.Rapid>=25}},
	{"Fulgur","75 acertos rápidos",func(s Stats)bool{return s.Rapid>=75}},
	{"Constans","10 respostas corretas consecutivas",func(s Stats)bool{return s.BestStreak>=10}},
	{"Exactus","25 respostas corretas consecutivas",func(s Stats)bool{return s.BestStreak>=25}},
	{"Ingeniosus","20 acertos no difícil",func(s Stats)bool{return s.HardCorrect>=20}},
	{"Versatilis","10 acertos em cada uma das quatro modalidades",func(s Stats)bool{
		for _,m:=range []Mode{Arithmetic,Fractions,Sequences,Riddles}{if s.ByMode[m]<10{return false}}
		return true
	}},
}

var aenigmaHonors = []honor{
	{"Tiro Aenigmatum","1 acerto",func(s Stats)bool{return s.Correct>=1}},
	{"Solutor","10 acertos",func(s Stats)bool{return s.Correct>=10}},
	{"Scrutator","50 acertos",func(s Stats)bool{return s.Correct>=50}},
	{"Magister Aenigmatum","150 acertos",func(s Stats)bool{return s.Correct>=150}},
	{"Sagax","5 acertos rápidos",func(s Stats)bool{return s.Rapid>=5}},
	{"Fulmen Mentis","25 acertos rápidos",func(s Stats)bool{return s.Rapid>=25}},
	{"Constans Aenigmatum","10 acertos consecutivos",func(s Stats)bool{return s.BestStreak>=10}},
	{"Exactus Aenigmatum","25 acertos consecutivos",func(s Stats)bool{return s.BestStreak>=25}},
	{"Ingeniosus Aenigmatum","20 acertos no difícil",func(s Stats)bool{return s.HardCorrect>=20}},
	{"Versatilis Aenigmatum","5 acertos em cada categoria",func(s Stats)bool{
		for _,m:=range aenigmaCategories {if s.ByMode[m]<5{return false}}
		return true
	}},
}

func honorsFor(aenigma bool) []honor {
	if aenigma{return aenigmaHonors}
	return honors
}

func titles(s Stats) []string {return titlesFor(s,false)}

func titlesFor(s Stats,aenigma bool) []string {
	var out []string
	for _,h := range honorsFor(aenigma) { if h.earned(s) {out=append(out,h.title)} }
	return out
}

func (s Stats) Profile() string {
	total:=s.Correct+s.Wrong
	accuracy,average,best:="—","—","—"
	if total>0 {accuracy=fmt.Sprintf("%.1f%%",100*float64(s.Correct)/float64(total))}
	if s.Correct>0 {
		average=formatTime(time.Duration(s.CorrectMillis/int64(s.Correct))*time.Millisecond)
		best=formatTime(time.Duration(s.BestMillis)*time.Millisecond)
	}
	t:=strings.Join(titles(s)," · ")
	if t=="" {t="Nenhuma por enquanto"}
	return fmt.Sprintf("🧮 *CALCULUS — PERSONA*\n\n*%s*\nPontos: %d\nAcertos: %d | Erros: %d\nAproveitamento: %s\nTempo médio dos acertos: %s\nMelhor tempo: %s\nAcertos rápidos: %d\nSequência atual / recorde: %d / %d\nAcertos difíceis: %d\n\n*Acertos por modalidade*\nAritmética: %d\nFrações: %d\nSequências: %d\nEnigmas: %d\n\n🏅 *Conquistas*\n%s",s.Name,s.Points,s.Correct,s.Wrong,accuracy,average,best,s.Rapid,s.Streak,s.BestStreak,s.HardCorrect,s.ByMode[Arithmetic],s.ByMode[Fractions],s.ByMode[Sequences],s.ByMode[Riddles],t)
}

func HonorsText() string {
	var b strings.Builder
	b.WriteString("🏅 *CALCULUS — HONORES*\n\n*Pontos por acerto:* fácil +60, médio +100, difícil +150.\n*Erro:* perde 1/4 da base (15, 25 ou 37).\n*Velocidade:* até +50% da base, decrescendo conforme o tempo. Sem resposta, não ganha nem perde pontos; não interrompe a sequência.\n\n*Tempo de referência para o bônus (fácil/médio/difícil):*\n• Aritmética: 15/25/40s\n• Frações e sequências: 20/30/45s\n• Enigmas: 30/45/60s\nUm acerto é rápido quando ocorre até metade do tempo de referência.\n\n*Conquistas:*")
	for _,h:=range honors {fmt.Fprintf(&b,"\n• *%s* — %s.",h.title,h.condition)}
	b.WriteString("\n\nA classificação é própria do Calculus e não altera os pontos das curiosidades.")
	return b.String()
}

func (s Stats) AenigmaProfile() string {
	total:=s.Correct+s.Wrong
	accuracy,average,best:="—","—","—"
	if total>0 {accuracy=fmt.Sprintf("%.1f%%",100*float64(s.Correct)/float64(total))}
	if s.Correct>0 {
		average=formatTime(time.Duration(s.CorrectMillis/int64(s.Correct))*time.Millisecond)
		best=formatTime(time.Duration(s.BestMillis)*time.Millisecond)
	}
	var b strings.Builder
	fmt.Fprintf(&b,"🧩 *AENIGMA — PERSONA*\n\n*%s*\nPontos: %d\nAcertos: %d | Erros: %d\nAproveitamento: %s\nTempo médio dos acertos: %s\nMelhor tempo: %s\nAcertos rápidos: %d\nSequência atual / recorde: %d / %d\nAcertos difíceis: %d\n\n*Acertos por categoria*",s.Name,s.Points,s.Correct,s.Wrong,accuracy,average,best,s.Rapid,s.Streak,s.BestStreak,s.HardCorrect)
	for _,m:=range aenigmaCategories {fmt.Fprintf(&b,"\n%s: %d",m,s.ByMode[m])}
	t:=strings.Join(titlesFor(s,true)," · ")
	if t==""{t="Nenhuma por enquanto"}
	fmt.Fprintf(&b,"\n\n🏅 *Conquistas*\n%s",t)
	return b.String()
}

func AenigmaHonorsText() string {
	var b strings.Builder
	b.WriteString("🏅 *AENIGMA — HONORES*\n\n*Pontos por acerto:* fácil +60, médio +100, difícil +150.\n*Erro:* −15, −25 ou −37 conforme a dificuldade.\n*Velocidade:* até +50% da base, decrescendo conforme o prazo da categoria. Acerto rápido: até metade do prazo. Sem resposta não perde pontos nem a sequência.\n\n*Conquistas:*")
	for _,h:=range aenigmaHonors {fmt.Fprintf(&b,"\n• *%s* — %s.",h.title,h.condition)}
	b.WriteString("\n\nClassificação independente das curiosidades, Calculus e Duellum.")
	return b.String()
}

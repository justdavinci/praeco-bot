package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/calculus"
)

func TestAenigmaDispatch(t *testing.T) {
	ctx:=context.Background()
	out:=&quizTransport{}
	game,err:=calculus.NewAenigma(out)
	if err!=nil{t.Fatal(err)}
	owner:=Participant{IDs:[]string{"owner@lid"},Primary:"owner@lid",Name:"Owner"}
	member:=Participant{IDs:[]string{"member@lid"},Primary:"member@lid",Name:"Member"}
	api:=&groupFake{ps:[]Participant{owner,member}}
	h:=Handler{API:api,Group:"cert@g.us",Aenigma:game,CertamenOnly:true}
	event:=0
	send:=func(p Participant,text,quote string){
		event++
		h.Handle(ctx,Message{Group:h.Group,ID:fmt.Sprint(event),SenderIDs:p.IDs,Text:text,QuoteID:quote})
	}
	send(owner,"!$enig lógica difícil","")
	if len(out.messages)!=1||!strings.Contains(out.messages[0],"Dedução lógica")||!strings.Contains(out.messages[0],"!senig"){t.Fatal(out.messages)}
	id:=out.ids[0]
	send(member,"b",id)
	send(member,"a",id)
	send(member,"!senig","")
	if len(out.messages)!=1||len(api.replies)!=1||!strings.Contains(api.replies[0],"Somente"){t.Fatal("unauthorized closure")}
	send(owner,"!senig","")
	if len(out.messages)!=2||!strings.Contains(out.messages[1],"AENIGMA — SOLUTIO")||!strings.Contains(out.messages[1],"Member — B")||strings.Contains(out.messages[1],"Member — A"){t.Fatal(out.messages)}
	h.CertamenOnly=false;h.RedirectChallenges=true
	send(owner,"!$enig","")
	if len(api.replies)!=2||!strings.Contains(api.replies[1],"Certamen")||len(out.messages)!=2{t.Fatal("escaped Certamen")}
}

func TestAenigmaOptions(t *testing.T) {
	for _,test:=range []struct{args string;mode calculus.Mode;level calculus.Difficulty}{
		{"","",""},{"lógica difícil",calculus.Deduction,calculus.Hard},{"médio silogismos",calculus.Syllogisms,calculus.Medium},{"atenção",calculus.Attention,""},
	}{
		if mode,level,ok:=aenigmaOptions(test.args);!ok||mode!=test.mode||level!=test.level{t.Fatal(test,mode,level,ok)}
	}
	for _,args:=range []string{"logica verdade","facil dificil","invalid"}{
		if _,_,ok:=aenigmaOptions(args);ok{t.Fatal("unexpected filter",args)}
	}
}

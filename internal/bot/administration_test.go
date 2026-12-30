package bot

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type adminSenderFake struct{ texts []string; err error }
func (f *adminSenderFake) Connected()bool{return true}
func (f *adminSenderFake) NewID()string{return "test"}
func (f *adminSenderFake) Send(_ context.Context,text,id string)error{f.texts=append(f.texts,text);return f.err}

func TestEpistulaGroupAndPrivate(t *testing.T){
	ctx:=context.Background()
	p:=Participant{IDs:[]string{"member@lid"},Name:"Membro",Primary:"member@lid"}
	sender:=&adminSenderFake{}
	api:=&groupFake{ps:[]Participant{p}}
	h:=Handler{API:api,Administration:sender,Group:"main@g.us"}
	h.Handle(ctx,Message{Group:h.Group,Chat:h.Group,ID:"1",SenderIDs:p.IDs,Text:"!$epistula proposta | Uma leitura"})
	if len(sender.texts)!=1 || !strings.Contains(sender.texts[0],"Uma leitura") || len(api.replies)!=1 || strings.Contains(api.replies[0],"Uma leitura"){t.Fatal("public confirmation must not echo private inbox content")}
	priv:=&privateFake{ps:[]Participant{p}}
	ph:=PrivateHandler{API:priv,Administration:sender}
	ph.Handle(ctx,Message{Private:true,Chat:"member@lid",ID:"2",SenderIDs:p.IDs,Text:"!$epistula sugestão | Outra leitura"})
	if len(sender.texts)!=2 || len(priv.replies)!=1{t.Fatal("verified non-admin member should be able to contact staff privately")}
	ph.Handle(ctx,Message{Private:true,Chat:"unknown@lid",ID:"3",SenderIDs:[]string{"unknown@lid"},Text:"!$epistula spam"})
	if len(sender.texts)!=2 {t.Fatal("outsider delivered")}
	sender.err=errors.New("failed")
	ph.Handle(ctx,Message{Private:true,Chat:"member@lid",ID:"4",SenderIDs:p.IDs,Text:"!$epistula mensagem"})
	if len(priv.replies)!=2 || strings.Contains(priv.replies[1],"TRADITA"){t.Fatal("delivery failure was confirmed")}
}

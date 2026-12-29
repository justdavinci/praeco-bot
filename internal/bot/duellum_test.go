package bot

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/justdavinci/praeco-bot/internal/duellum"
	"github.com/justdavinci/praeco-bot/internal/provocation"
	_ "github.com/mattn/go-sqlite3"
)

type duelTestBank []provocation.Question
func(b duelTestBank)Load(context.Context)([]provocation.Question,error){return b,nil}

func TestDuelDispatchAndPrivateRoster(t *testing.T){
	ctx:=context.Background();db,err:=sql.Open("sqlite3",":memory:");if err!=nil{t.Fatal(err)};defer db.Close();db.SetMaxOpenConns(1)
	store:=duellum.Store{DB:db,Scope:"scope"};if err=store.Init();err!=nil{t.Fatal(err)}
	var bank duelTestBank;for i:=0;i<8;i++{bank=append(bank,provocation.Question{ID:fmt.Sprint(i),Discipline:"logica",Difficulty:"elementaris",Prompt:fmt.Sprintf("Pergunta %d\nA - correta\nB - b\nC - c\nD - d\nE - e",i),Answer:"Alternativa A."})}
	s:=&quizTransport{}
	game:=&duellum.Game{Store:store,Source:bank,Sender:s}
	a:=Participant{IDs:[]string{"a@lid"},Name:"Alice"}
	b:=Participant{IDs:[]string{"b@lid"},Name:"Bob"}
	api:=&groupFake{ps:[]Participant{a,b}}
	h:=Handler{API:api,Group:"cert@g.us",Duellum:game,CertamenOnly:true}
	h.Handle(ctx,Message{Group:h.Group,ID:"start",SenderIDs:a.IDs,Text:DuellumCommand+" @b logica",Mentioned:b.IDs})
	if len(s.messages)!=1||!strings.Contains(s.messages[0],"Bob"){t.Fatalf("invite failed: %v",s.messages)}
	h.Handle(ctx,Message{Group:h.Group,ID:"accept",SenderIDs:b.IDs,Text:DuellumCommand+" accepto"})
	if len(s.messages)!=2{t.Fatal("accept failed")}
	_,after,ok:=strings.Cut(s.messages[1],"!$duellum ");if !ok{t.Fatal("missing answer code")}
	fields:=strings.Fields(after);code:=fields[0]
	private:=PrivateHandler{Duellum:game,DuelAPI:api}
	private.Handle(ctx,Message{Private:true,Chat:"stranger@lid",ID:"stranger",SenderIDs:[]string{"stranger@lid"},Text:DuellumCommand+" "+code+" A"})
	private.Handle(ctx,Message{Private:true,Chat:"a@lid",ID:"answer-A",SenderIDs:a.IDs,Text:DuellumCommand+" "+code+" A"})
	private.Handle(ctx,Message{Private:true,Chat:"b@lid",ID:"answer-B",SenderIDs:b.IDs,Text:DuellumCommand+" "+code+" B"})
	game.Tick(ctx)
	if len(s.messages)!=3||!strings.Contains(s.messages[2],"Alice: A · Bob: B"){t.Fatalf("private answer dispatch failed: %v",s.messages)}
}

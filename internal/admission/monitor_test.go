package admission

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	githubapi "github.com/justdavinci/praeco-bot/internal/github"
	_ "github.com/mattn/go-sqlite3"
)

type fakeRepo struct { path string; raw []byte; reads int }
func (f *fakeRepo) RequirePrivate(context.Context,string)error{return nil}
func (f *fakeRepo) ListFiles(context.Context,string,string,string,string)(githubapi.Directory,error){
	return githubapi.Directory{Files:[]githubapi.DirectoryFile{{Path:f.path,Type:"file"}},ETag:"etag"},nil
}
func (f *fakeRepo) GetFile(context.Context,string,string,string,string)(githubapi.File,error){f.reads++;return githubapi.File{Content:f.raw},nil}

type fakeSender struct { ids,texts []string; fail bool }
func (f *fakeSender) Connected()bool{return true}
func (f *fakeSender) NewID()string{return "test"}
func (f *fakeSender) Send(_ context.Context,text,id string)error{
	f.ids=append(f.ids,id); f.texts=append(f.texts,text)
	if f.fail{return errors.New("temporary error")};return nil
}

func TestNewAdmissionAndRetry(t *testing.T){
	ctx:=context.Background()
	db,e:=sql.Open("sqlite3",t.TempDir()+"/state.sqlite")
	if e!=nil {t.Fatal(e)};defer db.Close();db.SetMaxOpenConns(1)
	id:="b628dd13-f8de-4bb7-8b9a-365d19165cf1"
	s:=Submission{Version:1,ID:id,SubmittedAt:time.Now(),Answers:Answers{Name:"Teste",Email:"test@example.org",WhatsApp:"+1 (202) 555-0146",Area:"Lógica",Reason:"Aprender",Contribution:"Leituras",Activities:"Sim",Skills:"Latim"},Terms:Terms{Rules:true,Respect:true,Purpose:true,Privacy:true}}
	raw,e:=json.Marshal(s);if e!=nil {t.Fatal(e)}
	f:=&fakeRepo{path:Directory+"/"+id+".json",raw:raw}
	sender:=&fakeSender{fail:true}
	m:=Monitor{API:f,Sender:sender,DB:db,Repo:"owner/private",Branch:"main",Location:time.UTC}
	if e=m.Init();e!=nil {t.Fatal(e)}
	if _,e=m.poll(ctx,"");e!=nil {t.Fatal(e)}
	if e=m.drain(ctx);e==nil {t.Fatal("expected delivery failure")}
	if len(sender.ids)!=1{t.Fatal("expected one delivery")}
	sender.fail=false
	// Re-polling the same file must not duplicate the outbox.
	if _,e=m.poll(ctx,"");e!=nil {t.Fatal(e)}
	if f.reads!=1{t.Fatal("already processed file fetched again")}
	if e=m.drain(ctx);e!=nil {t.Fatal(e)}
	if len(sender.ids)!=2 || sender.ids[0]!=sender.ids[1] || !strings.Contains(sender.texts[1],"test@example.org") || !strings.Contains(sender.texts[1],"*WhatsApp:* +1 (202) 555-0146"){t.Fatal("retry must reuse ID and preserve data")}
	if e=m.drain(ctx);e!=nil || len(sender.ids)!=2 {t.Fatal("acknowledged record re-delivered")}
	// Older submissions did not have a WhatsApp field.
	s.Answers.WhatsApp=""
	raw,_=json.Marshal(s)
	legacy,e:=parse(f.path,raw)
	if e!=nil || !strings.Contains(render(legacy,"private",time.UTC)[0],"*WhatsApp:* Não informado") {t.Fatal("legacy admission must remain readable")}
	s.Answers.WhatsApp="123 invalid"
	raw,_=json.Marshal(s)
	if _,e=parse(f.path,raw);e==nil {t.Fatal("invalid WhatsApp accepted")}
	s.Answers.WhatsApp=""
	s.Terms.Privacy=false;raw,_=json.Marshal(s)
	if _,e=parse(f.path,raw);e==nil {t.Fatal("missing consent accepted")}
}

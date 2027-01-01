package calculus

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func testStore(t *testing.T, path string) *Store {
	t.Helper()
	db,err:=sql.Open("sqlite3",path)
	if err!=nil{t.Fatal(err)}
	db.SetMaxOpenConns(1)
	t.Cleanup(func(){db.Close()})
	s:=&Store{DB:db,Scope:"test"}
	if err=s.Init();err!=nil{t.Fatal(err)}
	return s
}

func TestSpeedScoring(t *testing.T) {
	for _,mode:=range []Mode{Arithmetic,Fractions,Sequences,Riddles} {
		for _,level:=range []Difficulty{Easy,Medium,Hard} {
			base,target:=basePoints(level),speedTarget(mode,level)
			a,b,fast:=grade(mode,level,true,0)
			if a!=base+base/2 || b!=base/2 || !fast {t.Fatal("maximum",a,b,fast)}
			c,_,fast:=grade(mode,level,true,target/2)
			if c<=base || c>=a || !fast {t.Fatal("half target",c,fast)}
			d,b,fast:=grade(mode,level,true,target/2+time.Millisecond)
			if d>c || fast {t.Fatal("boundary",d,fast)}
			e,b,fast:=grade(mode,level,true,target)
			if e!=base || b!=0 || fast {t.Fatal("late",e,b,fast)}
			f,b,fast:=grade(mode,level,false,0)
			if f!=-base/4 || b!=0 || fast {t.Fatal("incorrect",f,b,fast)}
		}
	}
}

func TestHonorsProgress(t *testing.T) {
	var st Stats
	for i:=0;i<5;i++ {st.add(Arithmetic,Easy,true,true,1000,90)}
	if got:=strings.Join(titles(st),",");got!="Tiro Calculi,Velox"{t.Fatal(got)}
	for i:=0;i<5;i++ {st.add(Arithmetic,Medium,true,false,15000,120)}
	if st.BestStreak!=10 || !strings.Contains(strings.Join(titles(st),","),"Constans"){t.Fatal(st)}
	st.add(Riddles,Hard,false,false,1000,-37)
	if st.Streak!=0 || st.BestStreak!=10 {t.Fatal(st)}
	for _,mode:=range []Mode{Fractions,Sequences,Riddles} {
		for i:=0;i<10;i++ {st.add(mode,Hard,true,true,1000,220)}
	}
	got:=strings.Join(titles(st),",")
	for _,title:=range []string{"Versatilis","Ingeniosus","Exactus","Fulmen"}{
		if !strings.Contains(got,title){t.Fatal("missing",title,got)}
	}
}

func TestStoredRoundIdempotentAndPersistent(t *testing.T) {
	ctx:=context.Background()
	path:=filepath.Join(t.TempDir(),"stats.sqlite")
	s:=testStore(t,path)
	g,f,now:=fixture()
	g.Store=s
	if msg:=g.StartMode(ctx,Riddles,Hard,[]string{"owner"});msg!=""{t.Fatal(msg)}
	r:=g.active
	*now=now.Add(10*time.Second)
	if !g.Answer(r.promptID,r.problem.answer.RatString(),"Alice",[]string{"alice","alias"},*now){t.Fatal("answer")}
	if !g.Answer(r.promptID,"-987654","Bob",[]string{"bob"},*now){t.Fatal("answer")}
	f.fail=true
	if msg:=g.Solve(ctx,[]string{"owner"},false);msg!=""{t.Fatal(msg)}
	if !r.scored || !r.closed || g.active==nil {t.Fatal("grade should persist before delivery")}
	if g.Answer(r.promptID,"0","Late",[]string{"late"},*now){t.Fatal("accepted after closure")}
	if _,err:=s.record(ctx,r);err!=nil{t.Fatal(err)}
	st,err:=s.Profile(ctx,Player{IDs:[]string{"alias"},Name:"Alice"})
	want,_,_:=grade(Riddles,Hard,true,10*time.Second)
	if err!=nil || st.Correct!=1 || st.Points!=want || st.Rapid!=1 {t.Fatal(st,err)}
	f.fail=false
	*now=now.Add(15*time.Second)
	g.Tick(ctx)
	g.Tick(ctx)
	if len(f.messages)!=2 || !strings.Contains(f.messages[1].text,"Tiro Calculi") || g.active!=nil{t.Fatal(f.messages)}
	if err=s.DB.Close();err!=nil{t.Fatal(err)}
	reopened:=testStore(t,path)
	st,err=reopened.Profile(ctx,Player{IDs:[]string{"alice"},Name:"Alice"})
	if err!=nil || st.Correct!=1 || st.Points!=want{t.Fatal(st,err)}
	st,err=reopened.Profile(ctx,Player{IDs:[]string{"bob"},Name:"Bob"})
	if err!=nil || st.Wrong!=1 || st.Points!=-37 || st.Rapid!=0{t.Fatal(st,err)}
	ranking,err:=reopened.Ranking(ctx,[]Player{{IDs:[]string{"alice","alias"},Name:"Alice"},{IDs:[]string{"alias"},Name:"Alice"},{IDs:[]string{"new"},Name:"New"}})
	if err!=nil || strings.Count(ranking,"Alice")!=1 || strings.Contains(ranking,"Bob") || strings.Contains(ranking,"New"){t.Fatal(ranking,err)}
}

func TestAliasMergePreservesEarliest(t *testing.T) {
	ctx:=context.Background()
	s:=testStore(t,":memory:")
	now:=time.Now()
	r:=&round{promptID:"one",mode:Arithmetic,level:Easy,started:now,answers:[]submission{
		{name:"A",ids:[]string{"a"},correct:false,elapsed:time.Second,received:now.Add(time.Second)},
		{name:"A",ids:[]string{"b"},correct:true,elapsed:2*time.Second,received:now.Add(2*time.Second)},
	}}
	if _,err:=s.record(ctx,r);err!=nil{t.Fatal(err)}
	st,err:=s.Profile(ctx,Player{IDs:[]string{"a","b"},Name:"A"})
	if err!=nil || st.Correct!=0 || st.Wrong!=1 || st.Points!=-15{t.Fatal(st,err)}
	r2:=&round{promptID:"two",mode:Arithmetic,level:Easy,started:now.Add(time.Minute),answers:[]submission{
		{name:"A",ids:[]string{"a"},correct:true,elapsed:time.Second,received:now.Add(time.Minute+time.Second)},
		{name:"A",ids:[]string{"b"},correct:true,elapsed:2*time.Second,received:now.Add(time.Minute+2*time.Second)},
	}}
	result,err:=s.record(ctx,r2)
	if err!=nil || len(result)!=1 {t.Fatal(result,err)}
	st,err=s.Profile(ctx,Player{IDs:[]string{"b"},Name:"A"})
	if err!=nil || st.Correct!=1 || st.Wrong!=1 {t.Fatal(st,err)}
}

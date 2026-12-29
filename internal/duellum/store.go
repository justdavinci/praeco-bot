package duellum

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

const InitialRating = 1500

type Player struct {
	IDs  []string
	Name string
}

type Stat struct {
	ID, Name                      string
	Rating, Wins, Losses, Draws     int
	Streak, BestStreak             int
}

func (s Stat) Honors() string {
	var titles []string
	if s.Wins >= 1 { titles = append(titles, "Tiro") }
	if s.Wins >= 10 { titles = append(titles, "Pugnator") }
	if s.Wins >= 25 { titles = append(titles, "Veteranus") }
	if s.BestStreak >= 10 { titles = append(titles, "Invictus") }
	if s.Wins >= 100 { titles = append(titles, "Magnus Pugnator") }
	if len(titles) == 0 { return "Sem distinções" }
	return strings.Join(titles, " · ")
}

type Store struct {
	DB *sql.DB
	Scope string
}

// Init runs only under the process's exclusive data-volume lock. Incomplete
// matches are voided on restart; completed transactions are never replayed.
func (s Store) Init() error {
	_, err := s.DB.Exec(`
CREATE TABLE IF NOT EXISTS duel_aliases(scope TEXT NOT NULL, alias TEXT NOT NULL, member TEXT NOT NULL, PRIMARY KEY(scope,alias));
CREATE TABLE IF NOT EXISTS duel_stats(scope TEXT NOT NULL, member TEXT NOT NULL, name TEXT NOT NULL, rating INTEGER NOT NULL DEFAULT 1500, wins INTEGER NOT NULL DEFAULT 0, losses INTEGER NOT NULL DEFAULT 0, draws INTEGER NOT NULL DEFAULT 0, streak INTEGER NOT NULL DEFAULT 0, best INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(scope,member));
CREATE TABLE IF NOT EXISTS duel_matches(scope TEXT NOT NULL, id TEXT NOT NULL, a TEXT NOT NULL, b TEXT NOT NULL, name_a TEXT NOT NULL, name_b TEXT NOT NULL, state TEXT NOT NULL CHECK(state IN ('open','complete','void')), winner INTEGER, score_a INTEGER, score_b INTEGER, rating_a INTEGER, rating_b INTEGER, delta INTEGER, reason TEXT, created INTEGER NOT NULL DEFAULT (unixepoch()), PRIMARY KEY(scope,id), CHECK(a<>b));
CREATE UNIQUE INDEX IF NOT EXISTS duel_one_open ON duel_matches(scope) WHERE state='open';`)
	if err != nil { return err }
	_, err = s.DB.Exec("UPDATE duel_matches SET state='void', reason='reinicio' WHERE scope=? AND state='open'", s.Scope)
	return err
}

func aliases(ids []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, ledger.Fingerprint(id))
		}
	}
	sort.Strings(out)
	return out
}

func same(a,b []string) bool {
	for _, x := range a { for _, y := range b { if x!="" && x==y { return true } } }
	return false
}

func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune("*_~`\u200b\u202e\u2066\u2067\u2068\u2069", r) { return -1 }
		return r
	}, ledger.Clean(name, 60))
	if name=="" { return "Membro" }
	return name
}

func (s Store) resolve(ctx context.Context, tx *sql.Tx, ids []string) (string,error) {
	hashes := aliases(ids)
	if len(hashes)==0 { return "", errors.New("missing verified identity") }
	member := ""
	for _, alias := range hashes {
		var found string
		err := tx.QueryRowContext(ctx,"SELECT member FROM duel_aliases WHERE scope=? AND alias=?",s.Scope,alias).Scan(&found)
		if errors.Is(err,sql.ErrNoRows) { continue }
		if err!=nil { return "",err }
		if member!="" && found!=member { return "",errors.New("ambiguous duel identity") }
		member=found
	}
	if member=="" { member=hashes[0] }
	for _, alias := range hashes {
		if _,err:=tx.ExecContext(ctx,"INSERT OR IGNORE INTO duel_aliases(scope,alias,member) VALUES(?,?,?)",s.Scope,alias,member);err!=nil { return "",err }
	}
	return member,nil
}

// Reserve is durable and idempotent by challenge event ID. The partial
// unique index is a second line of defense against simultaneous matches.
func (s Store) Reserve(ctx context.Context,id string,a,b Player) error {
	tx,err:=s.DB.BeginTx(ctx,nil); if err!=nil { return err }; defer tx.Rollback()
	aid,err:=s.resolve(ctx,tx,a.IDs); if err!=nil { return err }
	bid,err:=s.resolve(ctx,tx,b.IDs); if err!=nil { return err }
	if aid==bid { return errors.New("self duel") }
	_,err=tx.ExecContext(ctx,"INSERT INTO duel_matches(scope,id,a,b,name_a,name_b,state) VALUES(?,?,?,?,?,?,'open')",s.Scope,id,aid,bid,cleanName(a.Name),cleanName(b.Name))
	if err!=nil { return err }
	return tx.Commit()
}

func (s Store) Void(ctx context.Context,id,reason string) error {
	_,err:=s.DB.ExecContext(ctx,"UPDATE duel_matches SET state='void',reason=? WHERE scope=? AND id=? AND state='open'",reason,s.Scope,id)
	return err
}

type Outcome struct { A,B,Delta int }

func Elo(a,b,winner int) int {
	expected:=1/(1+math.Pow(10,float64(b-a)/400))
	actual:=0.5
	if winner==0 { actual=1 } else if winner==1 { actual=0 }
	return int(math.Round(32*(actual-expected)))
}

func (s Store) Complete(ctx context.Context,id string,winner,scoreA,scoreB int,reason string) (Outcome,error) {
	var out Outcome
	if winner < -1 || winner > 1 { return out,errors.New("invalid winner") }
	tx,err:=s.DB.BeginTx(ctx,nil); if err!=nil { return out,err }; defer tx.Rollback()
	var a,b,na,nb,state string
	var ra,rb,delta sql.NullInt64
	err=tx.QueryRowContext(ctx,"SELECT a,b,name_a,name_b,state,rating_a,rating_b,delta FROM duel_matches WHERE scope=? AND id=?",s.Scope,id).Scan(&a,&b,&na,&nb,&state,&ra,&rb,&delta)
	if err!=nil { return out,err }
	if state=="complete" { return Outcome{int(ra.Int64),int(rb.Int64),int(delta.Int64)},nil }
	if state!="open" { return out,errors.New("duel not open") }
	for _, p:=range []struct{id,name string}{{a,na},{b,nb}} {
		if _,err=tx.ExecContext(ctx,"INSERT OR IGNORE INTO duel_stats(scope,member,name) VALUES(?,?,?)",s.Scope,p.id,p.name);err!=nil{return out,err}
	}
	var ratings [2]int
	for i,id:=range []string{a,b} {
		if err=tx.QueryRowContext(ctx,"SELECT rating FROM duel_stats WHERE scope=? AND member=?",s.Scope,id).Scan(&ratings[i]);err!=nil{return out,err}
	}
	d:=Elo(ratings[0],ratings[1],winner)
	out=Outcome{ratings[0]+d,ratings[1]-d,d}
	r,err:=tx.ExecContext(ctx,"UPDATE duel_matches SET state='complete',winner=?,score_a=?,score_b=?,rating_a=?,rating_b=?,delta=?,reason=? WHERE scope=? AND id=? AND state='open'",winner,scoreA,scoreB,out.A,out.B,d,reason,s.Scope,id)
	if err!=nil{return out,err}; n,err:=r.RowsAffected();if err!=nil||n!=1{return out,errors.New("duel completion conflict")}
	for i,p:=range []struct{id,name string; rating int}{{a,na,out.A},{b,nb,out.B}} {
		win,loss,draw:=0,0,0
		if winner<0{draw=1}else if winner==i{win=1}else{loss=1}
		_,err=tx.ExecContext(ctx,`UPDATE duel_stats SET name=?,rating=?,wins=wins+?,losses=losses+?,draws=draws+?,best=MAX(best,CASE WHEN ?=1 THEN streak+1 ELSE 0 END),streak=CASE WHEN ?=1 THEN streak+1 ELSE 0 END WHERE scope=? AND member=?`,p.name,p.rating,win,loss,draw,win,win,s.Scope,p.id)
		if err!=nil{return out,err}
	}
	return out,tx.Commit()
}

// Ranking lists only verified current members, addressing aliases without
// exposing phone numbers or IDs in the resulting message.
func (s Store) Ranking(ctx context.Context,roster []Player) ([]Stat,error) {
	lookup:=map[string]string{}
	rows,err:=s.DB.QueryContext(ctx,"SELECT alias,member FROM duel_aliases WHERE scope=?",s.Scope)
	if err!=nil{return nil,err}
	for rows.Next(){var a,m string;if err=rows.Scan(&a,&m);err!=nil{rows.Close();return nil,err};lookup[a]=m}
	err=rows.Err();rows.Close();if err!=nil{return nil,err}
	names:=map[string]string{}
	for _,p:=range roster{
		id:="";ambiguous:=false
		for _,a:=range aliases(p.IDs){if m:=lookup[a];m!=""{if id!=""&&id!=m{ambiguous=true;break};id=m}}
		if id!=""&&!ambiguous{names[id]=cleanName(p.Name)}
	}
	rows,err=s.DB.QueryContext(ctx,"SELECT member,name,rating,wins,losses,draws,streak,best FROM duel_stats WHERE scope=? ORDER BY rating DESC,wins DESC,member",s.Scope)
	if err!=nil{return nil,err};defer rows.Close()
	var out []Stat
	for rows.Next(){var st Stat;if err=rows.Scan(&st.ID,&st.Name,&st.Rating,&st.Wins,&st.Losses,&st.Draws,&st.Streak,&st.BestStreak);err!=nil{return nil,err};if name,ok:=names[st.ID];ok{if name!="Membro"{st.Name=name};out=append(out,st)}}
	return out,rows.Err()
}

func RankingText(stats []Stat) string {
	if len(stats)==0{return "⚔️ *DUELLUM — CLASSIFICATIO*\n\nNenhum duelo concluído pelos membros atuais."}
	var b strings.Builder
	b.WriteString("⚔️ *DUELLUM — CLASSIFICATIO*\n\n")
	for i,s:=range stats{
		if i>=20{break}
		fmt.Fprintf(&b,"%d. *%s* — %d Elo\n%d V · %d D · %d E · Série: %d\n%s\n\n",i+1,s.Name,s.Rating,s.Wins,s.Losses,s.Draws,s.Streak,s.Honors())
	}
	return strings.TrimSpace(b.String())
}

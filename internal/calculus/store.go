package calculus

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/justdavinci/praeco-bot/internal/ledger"
)

type Store struct {
	DB *sql.DB
	Scope string
	Aenigma bool
}

type Player struct {
	IDs []string
	Name string
}

func (s Store) Init() error {
	_,err:=s.DB.Exec(`
CREATE TABLE IF NOT EXISTS calc_aliases(scope TEXT NOT NULL, alias TEXT NOT NULL, member TEXT NOT NULL, PRIMARY KEY(scope,alias));
CREATE TABLE IF NOT EXISTS calc_rounds(scope TEXT NOT NULL, id TEXT NOT NULL, completed INTEGER NOT NULL, PRIMARY KEY(scope,id));
CREATE TABLE IF NOT EXISTS calc_answers(scope TEXT NOT NULL, round_id TEXT NOT NULL, member TEXT NOT NULL, name TEXT NOT NULL, mode TEXT NOT NULL, level TEXT NOT NULL, correct INTEGER NOT NULL CHECK(correct IN (0,1)), rapid INTEGER NOT NULL CHECK(rapid IN (0,1)), elapsed INTEGER NOT NULL CHECK(elapsed>=0), received INTEGER NOT NULL, points INTEGER NOT NULL, PRIMARY KEY(scope,round_id,member));
CREATE INDEX IF NOT EXISTS calc_answers_member ON calc_answers(scope,member,received);
`)
	return err
}

func aliasHashes(ids []string) []string {
	var out []string
	seen:=map[string]bool{}
	for _,id:=range ids { if id!="" && !seen[id] {seen[id]=true;out=append(out,ledger.Fingerprint(id))} }
	sort.Strings(out)
	return out
}

func cleanName(name string) string {
	name=strings.Map(func(r rune)rune{
		if strings.ContainsRune("*_~`\u200b\u202e\u2066\u2067\u2068\u2069",r){return -1}
		return r
	},ledger.Clean(name,60))
	if name=="" {return "Membro"}
	return name
}

// Link only verified aliases, merging old histories with at most one answer
// per round and retaining the earliest if both aliases had answered.
func (s Store) resolve(ctx context.Context, tx *sql.Tx, ids []string) (string,error) {
	hashes:=aliasHashes(ids)
	if len(hashes)==0{return "",errors.New("missing verified calculus identity")}
	known:=map[string]bool{}
	for _,a:=range hashes {
		var found string
		err:=tx.QueryRowContext(ctx,"SELECT member FROM calc_aliases WHERE scope=? AND alias=?",s.Scope,a).Scan(&found)
		if err==nil {known[found]=true} else if !errors.Is(err,sql.ErrNoRows){return "",err}
	}
	var members []string
	for m:=range known {members=append(members,m)}
	sort.Strings(members)
	member:=hashes[0]
	if len(members)>0 {member=members[0]}
	for _,other:=range members {
		if other==member {continue}
		_,err:=tx.ExecContext(ctx,`
INSERT INTO calc_answers(scope,round_id,member,name,mode,level,correct,rapid,elapsed,received,points)
SELECT scope,round_id,?,name,mode,level,correct,rapid,elapsed,received,points FROM calc_answers WHERE scope=? AND member=?
ON CONFLICT(scope,round_id,member) DO UPDATE SET name=excluded.name,mode=excluded.mode,level=excluded.level,correct=excluded.correct,rapid=excluded.rapid,elapsed=excluded.elapsed,received=excluded.received,points=excluded.points WHERE excluded.received<calc_answers.received
`,member,s.Scope,other)
		if err!=nil{return "",err}
		if _,err=tx.ExecContext(ctx,"DELETE FROM calc_answers WHERE scope=? AND member=?",s.Scope,other);err!=nil{return "",err}
		if _,err=tx.ExecContext(ctx,"UPDATE calc_aliases SET member=? WHERE scope=? AND member=?",member,s.Scope,other);err!=nil{return "",err}
	}
	for _,a:=range hashes {
		if _,err:=tx.ExecContext(ctx,"INSERT INTO calc_aliases(scope,alias,member) VALUES(?,?,?) ON CONFLICT(scope,alias) DO UPDATE SET member=excluded.member",s.Scope,a,member);err!=nil{return "",err}
	}
	return member,nil
}

func (s Store) readStats(ctx context.Context, tx *sql.Tx, member string) (Stats,error) {
	var st Stats
	rows,err:=tx.QueryContext(ctx,"SELECT name,mode,level,correct,rapid,elapsed,points FROM calc_answers WHERE scope=? AND member=? ORDER BY received,round_id",s.Scope,member)
	if err!=nil{return st,err}
	defer rows.Close()
	for rows.Next(){
		var m Mode
		var l Difficulty
		var correct,rapid bool
		var ms int64
		var points int
		if err=rows.Scan(&st.Name,&m,&l,&correct,&rapid,&ms,&points);err!=nil{return st,err}
		st.add(m,l,correct,rapid,ms,points)
	}
	return st,rows.Err()
}

// Record the whole closed round atomically. Retried sends or repeated solves
// cannot score a round twice. All identities are resolved before inserting.
func (s Store) record(ctx context.Context,r *round) ([]submission,error) {
	tx,err:=s.DB.BeginTx(ctx,nil)
	if err!=nil{return nil,err}
	defer tx.Rollback()
	res,err:=tx.ExecContext(ctx,"INSERT OR IGNORE INTO calc_rounds(scope,id,completed) VALUES(?,?,?)",s.Scope,r.promptID,r.started.UnixMilli())
	if err!=nil{return nil,err}
	n,err:=res.RowsAffected()
	if err!=nil{return nil,err}
	entries:=append([]submission(nil),r.answers...)
	sort.SliceStable(entries,func(i,j int)bool{return entries[i].received.Before(entries[j].received)})
	// Resolve all aliases first, then re-read their canonical members after any merges.
	for _,a:=range entries {if _,err=s.resolve(ctx,tx,a.ids);err!=nil{return nil,err}}
	var out []submission
	seen:=map[string]bool{}
	for _,a:=range entries {
		m,err:=s.resolve(ctx,tx,a.ids)
		if err!=nil{return nil,err}
		if seen[m] {continue}
		seen[m]=true
		a.name=cleanName(a.name)
		a.points,a.bonus,a.rapid=grade(r.mode,r.level,a.correct,a.elapsed)
		if n!=0 {
			before,err:=s.readStats(ctx,tx,m)
			if err!=nil{return nil,err}
			_,err=tx.ExecContext(ctx,`INSERT INTO calc_answers(scope,round_id,member,name,mode,level,correct,rapid,elapsed,received,points) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,s.Scope,r.promptID,m,a.name,r.mode,r.level,a.correct,a.rapid,a.elapsed.Milliseconds(),a.received.UnixMilli(),a.points)
			if err!=nil{return nil,err}
			after,err:=s.readStats(ctx,tx,m)
			if err!=nil{return nil,err}
			for _,h:=range honorsFor(s.Aenigma) {if !h.earned(before)&&h.earned(after){a.unlocked=append(a.unlocked,h.title)}}
		}
		out=append(out,a)
	}
	if err=tx.Commit();err!=nil{return nil,err}
	return out,nil
}

func (s Store) Profile(ctx context.Context,p Player) (Stats,error) {
	tx,err:=s.DB.BeginTx(ctx,nil)
	if err!=nil{return Stats{},err}
	defer tx.Rollback()
	m,err:=s.resolve(ctx,tx,p.IDs)
	if err!=nil{return Stats{},err}
	st,err:=s.readStats(ctx,tx,m)
	st.Name=cleanName(p.Name)
	if err!=nil{return st,err}
	return st,tx.Commit()
}

// Rank only current verified group members. No private WhatsApp ID is shown.
func (s Store) Ranking(ctx context.Context,players []Player) (string,error) {
	tx,err:=s.DB.BeginTx(ctx,nil)
	if err!=nil{return "",err}
	defer tx.Rollback()
	for _,p:=range players {
		if len(aliasHashes(p.IDs))==0{continue}
		if _,err=s.resolve(ctx,tx,p.IDs);err!=nil{return "",err}
	}
	var ranked []Stats
	seen:=map[string]bool{}
	for _,p:=range players {
		if len(aliasHashes(p.IDs))==0{continue}
		m,err:=s.resolve(ctx,tx,p.IDs)
		if err!=nil{return "",err}
		if seen[m]{continue}
		seen[m]=true
		st,err:=s.readStats(ctx,tx,m)
		if err!=nil{return "",err}
		if st.Correct+st.Wrong==0{continue}
		st.Name=cleanName(p.Name)
		ranked=append(ranked,st)
	}
	if err=tx.Commit();err!=nil{return "",err}
	sort.SliceStable(ranked,func(i,j int)bool{
		a,b:=ranked[i],ranked[j]
		if a.Points!=b.Points{return a.Points>b.Points}
		if a.Correct!=b.Correct{return a.Correct>b.Correct}
		if a.Wrong!=b.Wrong{return a.Wrong<b.Wrong}
		return a.Name<b.Name
	})
	var b strings.Builder
	if s.Aenigma {b.WriteString("🏆 *AENIGMA — CLASSIFICATIO*")} else {b.WriteString("🏆 *CALCULUS — CLASSIFICATIO*")}
	if len(ranked)==0{return b.String()+"\n\nAinda não há resultados.",nil}
	for i,st:=range ranked[:min(10,len(ranked))]{
		fmt.Fprintf(&b,"\n%d. %s — %d pts | %d ✅ %d ❌",i+1,st.Name,st.Points,st.Correct,st.Wrong)
	}
	return b.String(),nil
}

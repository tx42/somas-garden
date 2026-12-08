//go:build agent

// somas:api=9
package main

// TBD Funding2：保持冻结策略，标明首日融资改动。
// Traits: docs/TRAITS.md. Decide plays plannerConfig; config() is the trait population.

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

func config() Config {
	return Config{CastNo: false,Learn: 0,Pop: []Archetype{{Name: "varied",Share: 1,SD: 0.3,Mean: Traits{Hierarchy: 0.5,Parochialism: 0.25,Precision: 0.7,Reform: 0.5,Altruism: 0.7,Commitment: 0.75,Reciprocity: 0.5}}}}
}

func Decide(v View) Action { return decideBT(v,btConfig{Outside: 3,Placement: 1,Politics: 3},plannerConfig()) }

type Traits struct{ Hierarchy,Parochialism,Precision,Reform,Altruism,Commitment,Reciprocity float64 }

type Archetype struct {
	Name string `json:"name"`
	Share float64 `json:"share"`
	SD float64 `json:"sd"`
	Mean Traits `json:"mean"`
}

type Config struct {
	CastNo bool `json:"castNo"`
	Learn float64 `json:"learn"`
	Pop []Archetype `json:"pop"`
}

const (
	slackShare =0.85
	repFillTarget=0.9
	defendHorizon=5
	overdraw =1.1
	reserveMeals =2
	seedingDays =4
	contestDays =3
	maxAttempts =3
	planLimit =200000
	golden =0.6180339887498949
	pledgeFloor =0.2
	pledgeSpan =0.6
	wIdeology =0.7
	wNovelty =0.8
	steep =5.0
	stakeFound =2.0
	stakeOffice =1.5
	stakeJustice =1.0
	stakeQuota =0.5
	stakeRule =0.0
	trialDays =4
	deadZone =0.25
	lessonKept =0.85
	excluded =0.6
	moveOdds =0.5
)

const (
	familyMark =37
	familyMod =100
	typePlanner=1
	typeInward =3
	typeCodes =8
	teamMarks =12
)

const (
	planRelief =true
	takeSlack =true
	drawDown =true
	standForTrade=true
	calmDefence =true
	yieldToOthers=true
	weighTokens =true
	voteRules =true
	punish =false
)

type monthNote struct {
	Month int `json:"m"`
	Plot int `json:"p"`
	Score float64 `json:"s"`
	Excluded bool `json:"x,omitempty"`
}

type memory struct {
	Bridge *btBridgeMemory `json:"bridge,omitempty"`
	Bodies *btBodyMemory `json:"bodies,omitempty"`
	Quota *btQuotaMemory `json:"quotaState,omitempty"`
	BT *btMemory `json:"bt,omitempty"`
	Version int `json:"v"`
	Plot int `json:"plot"`
	Took [2]int `json:"took"`
	TookDay int `json:"tookDay"`
	Months []monthNote `json:"months,omitempty"`
	T []float64 `json:"t,omitempty"`
	Arch int `json:"arch,omitempty"`
	X map[string]*lesson `json:"x,omitempty"`
	B map[string]int `json:"b,omitempty"`
	W map[string][]int `json:"w,omitempty"`
	Bad []int `json:"bad,omitempty"`
	Law map[string]string `json:"law,omitempty"`
	Tr []trial `json:"tr,omitempty"`
	Res []float64 `json:"res,omitempty"`
	Score float64 `json:"sc,omitempty"`
	Dry bool `json:"dry,omitempty"`
}

type lesson struct {
	V float64 `json:"v"`
	N int `json:"n"`
}

type trial struct {
	Key string `json:"l"`
	K string `json:"k"`
	Day int `json:"d"`
	Was float64 `json:"b"`
}

type home struct {
	ID,Capacity int
	Government bool
	Residents []int
	Roles map[string]int
	Rules map[string]Rule
}

type world struct {
	bt btConfig
	tail tailMode
	plus uint8
	aid aidMode
	reliefRisk bool
	reliefTag bool
	coherentCache bool
	v *View
	plot *home
	need int
	index int
	team int
	mates []int
	n int
	stock int
	rate float64
	signed map[int]int
	mem memory
	t Traits
	r rng
	learn float64
}

func (w*world) born(cfg Config) bool {
	m:= &w.mem
	w.learn=cfg.Learn
	fresh:=len(m.T)!=7
	if fresh {
		pop:=cfg.Pop
		if len(pop)==0 {
			pop=config().Pop
		}
		copies:=max(1,w.v.Settings.Copies)
		u:=(float64(w.index%copies)+0.5)/float64(copies)
		total:=0.
		for _,a:=range pop {
			total += math.Max(0,a.Share)
		}
		k,reach:=len(pop)-1,0.
		for i,a:=range pop {
			if total>0 {
				reach += math.Max(0,a.Share)/total
			}
			if u<reach {
				k=i
				break
			}
		}
		a:=pop[k]
		r:=rng{uint64(w.v.RandomSeed)^uint64(w.me()+1)*0x9e3779b97f4a7c15}
		m.T=make([]float64,7)
		for i,mean:=range []float64{a.Mean.Hierarchy,a.Mean.Parochialism,a.Mean.Precision,a.Mean.Reform,a.Mean.Altruism,a.Mean.Commitment,a.Mean.Reciprocity} {
			m.T[i]=math.Max(0,math.Min(1,mean+a.SD*r.gauss()))
		}
		m.Arch=k
	}
	w.t=Traits{m.T[0],m.T[1],m.T[2],m.T[3],m.T[4],m.T[5],m.T[6]}
	return fresh
}

type rng struct{ s uint64 }

func (r*rng) next() uint64 {
	r.s += 0x9e3779b97f4a7c15
	z:=r.s
	z=(z^(z>>30))*0xbf58476d1ce4e5b9
	z=(z^(z>>27))*0x94d049bb133111eb
	return z^(z>>31)
}

func (r*rng) f() float64 { return float64(r.next()>>11)/(1<<53) }

func (r*rng) gauss() float64 {
	return math.Sqrt(-2*math.Log(math.Max(r.f(),1e-12)))*math.Cos(2*math.Pi*r.f())
}

func (w*world) act() Action {
	v:=w.v
	if v.Phase=="placement" {
		return w.placement()
	}
	if v.Phase=="month_end" {
		return w.monthEnd()
	}
	if w.plot==nil||!v.Self.Alive {
		return Action{}
	}
	switch v.Phase {
	case "harvest_order":
		return w.btRank(w.btScopeRank(w.coalitionRank(w.ranking())))
	case "harvest":
		return w.reliefHarvest(w.btFairHarvest(w.harvest()))
	case "pledges":
		return w.pledge()
	case "proposals":
		return w.btQuotaPropose(w.propose())
	case "voting":
		return w.btPoliticalVote(w.officeTokens(w.vote()))
	case "transfers":
		return w.btBridgeTransfer(w.btTerminalTransfer(w.btQuotaOrders(w.mutualAid(w.survivalCare(w.transfer())))))
	case "eating":
		return w.btPoliticalThink(w.btBridgeThink(w.aidThink(w.btCycle(w.mealCycle(w.eat())))))
	case "close":
		return w.closeDay()
	}
	return Action{}
}

func fallback(v*View) Action {
	need:=v.Settings.DailyFood
	switch v.Phase {
	case "harvest":
		return Action{Harvest: max(0,2*need-v.Self.Food)}
	case "eating":
		return Action{Eat: min(v.Self.Food,need),Think: v.Self.Mind}
	}
	return Action{}
}

func newWorld(v*View)*world {
	w:= &world{v: v,need: max(0,v.Settings.DailyFood),r: rng{uint64(v.RandomSeed)}}
	if json.Unmarshal(v.Memory,&w.mem)!=nil||w.mem.Version!=1 {
		w.mem=memory{Version: 1,Plot:-1,Took: [2]int{-1,-1}}
	}
	w.index,w.team=enrolment(v.Self.Name)
	w.rate=float64(v.Settings.DailyGrowthPercent)/100
	if v.Self.Plot<0||v.Self.Plot>=len(v.Plots) {
		return w
	}
	p:= &v.Plots[v.Self.Plot]
	w.plot= &home{ID: p.ID,Capacity: p.Capacity,Government: p.Government,Residents: p.Residents,Roles: p.Roles,Rules: p.Rules}
	w.n=len(p.Residents)
	if p.Stock!=nil {
		w.stock= *p.Stock
	}
	for _,id:=range w.plot.Residents {
		if w.mate(id) {
			w.mates=append(w.mates,id)
		}
	}
	sort.Ints(w.mates)
	if pc:=v.Settings.ProductiveCapacity; pc>0&&w.plot.Capacity>0 {
		c:=float64(w.plot.Capacity)
		w.rate=v.Settings.Growth*math.Min(float64(w.n),c/pc)/c
	}
	return w
}

// enrolment reads my name: "Team 07" is the seventh member of Team. The team's
// mark is made of the letters of its name.
func enrolment(name string) (index,team int) {
	i:=len(name)
	for i>0&&len(name)-i<6&&name[i-1]>='0'&&name[i-1]<='9' {
		i--
	}
	for _,c:=range name[i:] {
		index=index*10+int(c-'0')
	}
	for _,c:=range []byte(name[:i]) {
		team += int(c)
	}
	return max(0,index-1),team%teamMarks
}

func (w*world) mate(id int) bool {
	return id==w.me()||w.typeOf(id)>0&&w.signed[id]/typeCodes==w.team
}

func (w*world) cohort() (n int,first bool) {
	first=true
	for i:=0; i<max(w.v.Settings.Copies,w.index+1); i++ {
		if w.berth(i,nil)==w.v.Self.Plot {
			n++
			first=first&&i>=w.index
		}
	}
	return max(1,n),first
}

func (w*world) signedBy(id int) bool { return w.typeOf(id)>0 }

func (w*world) typeOf(id int) int {
	if w.signed==nil {
		w.signed=map[int]int{}
		y:=w.v.AbsoluteDay-1
		for i:=range w.v.Actions {
			e:= &w.v.Actions[i]
			if e.AbsoluteDay>y||w.v.Day<=1 {
				break
			}
			if code:=readSignature(e.Amount); e.Kind=="think"&&code>0 {
				w.signed[e.Actor]=code
			}
		}
	}
	return w.signed[id]%typeCodes
}

func (w*world) typeCode() int {
	if w.t.Parochialism>0.5 {
		return typeInward
	}
	return typePlanner
}

func (w*world) open(id int) bool {
	if id==w.me() {
		return w.typeCode()==typePlanner
	}
	return w.planner(id)&&w.typeOf(id)!=typeInward
}

func (w*world) roll() float64 { return float64(w.v.RandomSeed%10000)/10000 }

func (w*world) portion(amount int,share float64) int {
	x:=float64(amount)*math.Max(0,math.Min(1,share))
	whole:=math.Floor(x)
	if w.roll()<x-whole {
		whole++
	}
	return int(whole)
}

func (w*world) me() int { return w.v.Self.ID }

func (w*world) tradeRep() (int,bool) {
	if !w.plot.Government {
		return-1,false
	}
	id,ok:=w.plot.Roles["trade"]
	return id,ok
}

func (w*world) iAmRep() bool { id,ok:=w.tradeRep(); return ok&&id==w.me() }

func (w*world) capacity() int {
	if w.iAmRep() {
		return w.v.Settings.RepresentativeCapacity
	}
	return w.v.Settings.PersonalCapacity
}

func (w*world) lastDay() bool { return w.v.Day>=w.v.Settings.Days }

func (w*world) closing() bool { return drawDown&&w.lastDay() }

func (w*world) freeMind() float64 {
	m:=w.v.Self.Mind
	for _,p:=range w.v.Self.Pledges {
		m -= p
	}
	return math.Max(0,m)
}

func (w*world) meal() int {
	gap:=w.v.Settings.BodyCapacity-w.v.Self.Body
	if gap<=0 {
		return w.need
	}
	return w.need+int(math.Ceil(gap-1e-9))
}

func (w*world) planner(id int) bool { return w.mate(id)||w.signedBy(id) }

func (w*world) friend(id int) bool {
	if w.typeCode()==typeInward {
		return w.mate(id)
	}
	return w.planner(id)
}

func (w*world) lead() int {
	for _,id:=range w.plot.Residents {
		if w.friend(id) {
			return id
		}
	}
	return-1
}

func (w*world) crew() int {
	count:=0
	for _,id:=range w.plot.Residents {
		if w.planner(id) {
			count++
		}
	}
	if w.v.Day<=1 {
		count,_=w.cohort()
	}
	return max(1,count)
}

func (w*world) founder() bool {
	if w.v.Day<=1 {
		_,first:=w.cohort()
		return first
	}
	return w.lead()==w.me()
}

func (w*world) glutton(id int) bool { eaten,ok:=w.ate(id); return ok&&eaten>w.need+1 }

func (w*world) deadlocked() bool {
	if _,seated:=w.tradeRep(); seated {
		return false
	}
	for _,q:=range w.v.Proposals {
		if q!=nil&&q.Plot==w.plot.ID&&q.Input.Kind=="elect"&&q.Input.Key=="trade"&&(q.Status=="failed"||q.Status=="tied") {
			return true
		}
	}
	return false
}

// publicFood reads each listed individual's store from the public record:
// its newest event carries its present balance.
func (w*world) publicFood(ids []int) map[int]int {
	want:=make(map[int]bool,len(ids))
	for _,id:=range ids {
		want[id]=true
	}
	out:=make(map[int]int,len(ids))
	acts:=w.v.Actions
	for i:=len(acts)-1; i>=0&&len(want)>0; i-- {
		if e:= &acts[i]; want[e.Actor] {
			out[e.Actor]=e.Food
			delete(want,e.Actor)
		}
	}
	return out
}

func (w*world) harvested(day int) (others,total int,known bool) {
	if day<1||day<w.v.AbsoluteDay-1||w.v.Day-(w.v.AbsoluteDay-day)<1 {
		return 0,0,false
	}
	for i:=range w.v.Actions {
		e:= &w.v.Actions[i]
		if e.AbsoluteDay!=day||e.Kind!="harvest"||e.Plot!=w.plot.ID {
			continue
		}
		total += int(e.Amount)
		if !w.planner(e.Actor) {
			others += int(e.Amount)
		}
	}
	return others,total,true
}

func (w*world) ate(id int) (int,bool) {
	y:=w.v.AbsoluteDay-1
	for i:=range w.v.Actions {
		e:= &w.v.Actions[i]
		if e.AbsoluteDay==y&&e.Kind=="eat"&&e.Actor==id {
			return int(e.Amount),true
		}
	}
	return 0,false
}

func (w*world) daysLeft() int { return w.v.Settings.Days-w.v.Day+1 }

func (w*world) failsIn(stock,demand float64,beforeHarvest bool) (int,bool) {
	c:=float64(w.plot.Capacity)
	days:=w.daysLeft()
	t:=0
	if !beforeHarvest {
		stock=math.Min(c,stock*(1+w.rate))
		t=1
	}
	for ; t<days; t++ {
		stock -= demand
		if stock<=0 {
			return t,true
		}
		stock=math.Min(c,stock*(1+w.rate))
	}
	return 0,false
}

func (w*world) defending(beforeHarvest bool) bool {
	day:=w.v.AbsoluteDay
	var recent,earlier int
	if beforeHarvest {
		m:=w.recall()
		if m.TookDay!=day-1||(calmDefence&&w.v.Day<=2) {
			return false
		}
		earlier,recent=m.Took[0],m.Took[1]
	} else {
		var known,knownEarlier bool
		recent,_,known=w.harvested(day)
		earlier,_,knownEarlier=w.harvested(day-1)
		if !known||!knownEarlier {
			return false
		}
	}
	if !calmDefence {
		earlier=recent
	}
	if recent<0||earlier<0 {
		return false
	}
	demand:=float64(min(recent,earlier)+w.crew()*w.need)
	t,fails:=w.failsIn(float64(w.stock),demand,beforeHarvest)
	if !fails||t>=w.daysLeft()-1 {
		return false
	}
	imminent:=t==0||(!beforeHarvest&&t==1)
	sustainable:=float64(w.plot.Capacity)*w.rate/(1+w.rate)
	return imminent||((!calmDefence||demand>overdraw*sustainable)&&t<=defendHorizon)||w.outsideDepletion(min(recent,earlier),beforeHarvest)
}

func (w*world) closeDay() Action {
	m:=w.recall()
	day:=w.v.AbsoluteDay
	today,_,known:=w.harvested(day)
	if !known {
		today= -1
	}
	earlier:= -1
	if m.TookDay==day-1&&w.v.Day>1 {
		earlier=m.Took[1]
	}
	if w.coherentCache {
		earlier,today=w.coherentHarvest(day-1),w.coherentHarvest(day)
	}
	m.Took,m.TookDay=[2]int{earlier,today},day
	w.btBodyClose(&m)
	w.btQuotaClose(&m)
	if w.learn>0 {
		w.nightfall(&m)
	}
	return Action{Memory: remember(m)}
}

func (w*world) state(key string,r Rule) string {
	if r.Mode==w.unruled(key).Mode {
		return key+"="
	}
	return key+"="+r.Mode
}

func (w*world) regime() map[string]string {
	p:=w.plot
	sig:=map[string]string{"gov": "gov=","trade": "trade=","justice": "justice="}
	if p.Government {
		sig["gov"]="gov=on"
		if rep,ok:=p.Roles["trade"]; ok {
			sig["trade"]="trade=theirs"
			if w.friend(rep) {
				sig["trade"]="trade=ours"
			}
		}
		if _,ok:=p.Roles["justice"]; ok {
			sig["justice"]="justice=on"
		}
	}
	for _,key:=range []string{"quota","harvestOrder","tokenAllocation","threshold"} {
		sig[key]=w.state(key,w.standing(key))
	}
	return sig
}

func (w*world) worth(k string) float64 {
	if e:=w.mem.X[k]; e!=nil {
		return e.V
	}
	return 0
}

func (w*world) dread(k string) float64 { return w.learn*math.Max(0,-w.worth(k)) }

func (m*memory) teach(k string,d float64) {
	if m.X==nil {
		m.X=map[string]*lesson{}
	}
	if m.X[k]==nil {
		m.X[k]= &lesson{}
	}
	m.X[k].V=math.Max(-3,math.Min(3,m.X[k].V+d))
}

func mean(x []float64) float64 {
	sum:=0.
	for _,v:=range x {
		sum += v
	}
	return sum/float64(max(1,len(x)))
}

func last(x []float64,n int) []float64 { return x[max(0,len(x)-n):] }

func (w*world) nightfall(m*memory) {
	v:=w.v
	gain:=v.Self.Score-m.Score-v.Settings.StartingMind
	if v.Day>1 {
		gain=v.Self.Score-m.Score-v.Plots[v.Self.Plot].Regeneration
	}
	m.Score=v.Self.Score
	m.Dry=m.Dry||w.stock<w.n*w.need
	sig,before:=w.regime(),last(m.Res,trialDays)
	for _,key:=range []string{"gov","trade","justice","quota","harvestOrder","tokenAllocation","threshold"} {
		k:=sig[key]
		if m.Law[key]==k {
			continue
		}
		m.teach(k,0)
		m.X[k].N++
		if m.Law!=nil&&len(before)>=2&&k[len(k)-1]!='=' {
			m.Tr=append(m.Tr,trial{key,k,v.Day,mean(before)})
		}
	}
	m.Law,m.Res=sig,last(append(m.Res,gain),8)
	kept:=m.Tr[:0]
	for _,t:=range m.Tr {
		switch {
		case sig[t.Key]!=t.K:
		case v.Day-t.Day+1<trialDays:
			kept=append(kept,t)
		default:
			if d:=mean(last(m.Res,trialDays))-t.Was; math.Abs(d)>=deadZone {
				m.teach(t.K,math.Max(-1.5,math.Min(1.5,d)))
			}
		}
	}
	m.Tr=kept
	for _,q:=range v.Proposals {
		if q==nil||q.Plot!=w.plot.ID||q.Closes!=v.AbsoluteDay||q.Input.Kind!="policy" {
			continue
		}
		if m.W==nil {
			m.W=map[string][]int{}
		}
		tag:=q.Input.Key+"="+q.Input.Rule.Mode
		c:=m.W[tag]
		if len(c)!=2 {
			c=[]int{0,0}
		}
		if q.Status=="failed"||q.Status=="tied" {
			c[1] += 1+int(4*math.Max(0,0.5-float64(q.Yes)/float64(max(1,q.Total))))
		} else {
			c[0]++
		}
		m.W[tag]=c
	}
}

func (w*world) recall() memory { return w.mem }

func remember(m memory) json.RawMessage {
	b,err:=json.Marshal(m)
	if err!=nil {
		return nil
	}
	return b
}

func (w*world) placement() Action {
	plots:=w.v.Plots
	if len(plots)==0 {
		return Action{}
	}
	m:=w.recall()
	bad:=map[int]bool{}
	if w.learn>0 {
		for _,id:=range m.Bad {
			bad[id]=true
		}
		if len(bad)>=len(plots) {
			bad,m.Bad=map[int]bool{},nil
		}
	}
	choice:=w.berth(w.index,bad)
	choice=w.btPlacement(choice)
	m.Plot=choice
	return Action{PlotChoice:&choice,Memory: remember(m)}
}

func (w*world) berth(index int,bad map[int]bool) int {
	if choice,ok:=w.btBerth(index,bad); ok {
		return choice
	}
	plots:=w.v.Plots
	total:=0
	for i:=range plots {
		if !bad[i] {
			total += max(0,plots[i].Capacity)
		}
	}
	choice:=index%max(1,len(plots))
	if total>0 {
		_,u:=math.Modf((float64(index)+0.5)*golden)
		x,sum:=u*float64(total),0.
		for i:=range plots {
			if bad[i] {
				continue
			}
			sum += float64(max(0,plots[i].Capacity))
			if x<sum {
				choice=i
				break
			}
		}
	}
	return choice
}

func (w*world) monthEnd() Action {
	m:=w.recall()
	m.Months=append(m.Months,monthNote{Month: w.v.Month,Plot: m.Plot,Score: math.Round(w.v.Self.Score*100)/100,Excluded: w.v.Self.Exclusions>0})
	if len(m.Months)>48 {
		m.Months=m.Months[len(m.Months)-48:]
	}
	if w.learn>0 {
		if w.v.Self.Exclusions>0 {
			switch {
			case m.Dry:
				if w.r.f()<moveOdds&&!bad(m.Bad,m.Plot) {
					m.Bad=append(m.Bad,m.Plot)
				}
			case m.Law["gov"]=="gov=":
				m.teach("gov=",-excluded)
			case m.Law["trade"]=="trade=":
				m.teach("trade=",-excluded)
			}
		}
		for _,e:=range m.X {
			e.V=math.Round(e.V*lessonKept*1000)/1000
		}
		for tag,c:=range m.W {
			m.W[tag]=[]int{c[0]/2,c[1]/2}
		}
	}
	m.Law,m.Tr,m.Res,m.Score,m.Dry=nil,nil,nil,0,false
	return Action{Memory: remember(m)}
}

func bad(plots []int,id int) bool {
	for _,p:=range plots {
		if p==id {
			return true
		}
	}
	return false
}

func (w*world) ranking() Action {
	if w.plot.Rules["harvestOrder"].Mode=="random"||w.n==0 {
		return Action{}
	}
	if !w.btBroadBallot()&&w.stock>=w.n*(w.need+1) {
		return Action{}
	}
	residents:=append([]int(nil),w.plot.Residents...)
	food:=w.publicFood(residents)
	breached:=map[int]bool{}
	for i:=range w.v.Actions {
		if e:= &w.v.Actions[i]; e.Kind=="ration_breach"&&e.Plot==w.plot.ID {
			breached[e.Actor]=true
		}
	}
	full:=float64(w.v.Settings.PersonalCapacity)
	hunger:=make(map[int]float64,len(residents))
	for _,id:=range residents {
		hunger[id]=float64(food[id])
		if id==w.me() {
			hunger[id] -= (1-w.t.Altruism)*full
		}
		if w.mate(id) {
			hunger[id] -= w.t.Parochialism*full
		}
	}
	if w.plot.Government {
		for _,holder:=range w.plot.Roles {
			hunger[holder] -= (2*w.t.Hierarchy-1)*full
		}
	}
	sort.SliceStable(residents,func(i,j int) bool {
		a,b:=residents[i],residents[j]
		if breached[a]!=breached[b] {
			return !breached[a]
		}
		return hunger[a]<hunger[b]
	})
	return Action{HarvestRanking: residents}
}

func (w*world) harvest() Action {
	w.btStartHarvest()
	v:=w.v
	food:=v.Self.Food
	room:=max(0,w.capacity()-food)
	survive:=max(0,w.meal()-food)
	if w.plot.Capacity<=0||w.n==0 {
		return Action{Harvest: min(survive,room)}
	}
	c,s:=float64(w.plot.Capacity),float64(w.stock)
	n,k:=float64(w.n),float64(w.crew())
	others,_,known:=w.harvested(v.AbsoluteDay-1)
	expected:=(n-k)*float64(w.need+1)
	if known {
		expected=math.Max(float64(others),(n-k)*float64(w.need))
	}
	surplus:=math.Max(0,s-c/(1+w.rate))
	budget:=surplus*k/n
	if left:=surplus-float64(others); known&&left>budget {
		if takeSlack {
			budget=math.Max(budget,slackShare*left)
		}
	} else if known&&yieldToOthers {
		r:=w.t.Altruism*(1-w.t.Reciprocity*(1-(surplus-budget)/math.Max(1,float64(others))))
		budget=(1-r)*budget+r*math.Max(0,left)
	}
	switch {
	case !drawDown:
	case w.lastDay():
		budget=s-1.2*expected
	case v.Day==v.Settings.Days-1:
		floor:=math.Min(c,n*float64(w.need+2))/(1+w.rate)
		budget=math.Max(budget,slackShare*(s-floor-expected))
	}
	share:=math.Max(0,budget)/k
	request:=int(share)
	if w.roll()<share-math.Floor(share) {
		request++
	}
	request=max(request,survive)
	defending:=!w.lastDay()&&w.defending(true)
	if defending {
		request=w.btQuotaHarvest(w.btDefensiveRequest(room,survive))
	} else if q,ok:=w.plot.Rules["quota"]; ok&&!w.btQuotaTradeExempt()&&w.plot.Government&&q.Mode=="limited"&&int(q.Amount)>=w.need&&w.r.f()<0.15+0.85*w.t.Commitment+1e-9 {
		request=min(request,int(q.Amount))
	}
	return w.btHarvestMemory(Action{Harvest: max(0,min(request,room))})
}

func (w*world) failedMotions(kind,key string,mineOnly bool) int {
	count:=0
	for _,q:=range w.v.Proposals {
		if q==nil||q.Plot!=w.plot.ID||q.Input.Kind!=kind||q.Input.Key!=key {
			continue
		}
		if mineOnly&&q.Author!=w.me() {
			continue
		}
		switch q.Status {
		case "failed","tied","superseded","cancelled":
			count++
		}
	}
	return count
}

func (w*world) fairQuota() int {
	if q:=w.btQuotaLevel(); q>0 {
		return q
	}
	per:=0.
	if w.n>0 {
		per=float64(w.plot.Capacity)*w.rate/(1+w.rate)/float64(w.n)
	}
	q:=4*int(math.Ceil(per))
	return max(w.need+1,min(q,max(w.need+1,w.v.Settings.PersonalCapacity)))
}

func (w*world) quotaAcceptable(r Rule) bool {
	if w.btQuotaTight() {
		return r.Mode=="limited"&&int(r.Amount)==w.fairQuota()
	}
	return r.Mode=="limited"&&int(r.Amount)>=w.fairQuota()
}

func (w*world) pledge() Action {
	cost:=w.v.Settings.GovernmentCost
	if w.plot.Government||cost<=0||w.failedMotions("found","",false)>=maxAttempts {
		return Action{}
	}
	budget,mates:=w.v.Self.Mind-w.v.Settings.VoteCost,len(w.mates)
	if w.founder() {
		budget -= w.v.Settings.ProposalCost
	}
	if w.v.Day<=1 {
		mates,_=w.cohort()
	}
	willing:=math.Max(0,math.Min(1,(w.t.Commitment-pledgeFloor)/pledgeSpan+w.dread("gov=")))
	amount:=math.Min(budget,willing*math.Ceil(100*cost/float64(max(1,mates)))/100)
	amount=w.btPlacementPledge(amount)
	if amount<=0 {
		return Action{}
	}
	return Action{Pledge: map[string]float64{"local": amount}}
}

func (w*world) propose() Action {
	p:=w.plot
	urge:=0.
	if !p.Government {
		urge=w.dread("gov=")
	} else if _,seated:=w.tradeRep(); !seated {
		urge=w.dread("trade=")
	}
	if w.freeMind()<w.v.Settings.ProposalCost||w.r.f()>=0.3+0.7*w.t.Commitment+1e-9+urge {
		return Action{}
	}
	if !p.Government {
		if !w.founder()||w.failedMotions("found","",false)>=maxAttempts {
			return Action{}
		}
		return Action{Proposals: []Proposal{{Kind: "found",Plot: p.ID}}}
	}
	if w.lead()==w.me() {
		rep,seated:=w.tradeRep()
		challenge:=seated&&!w.friend(rep)&&(w.v.Day<=contestDays||w.glutton(rep))
		if standForTrade&&(!seated||challenge) {
			if w.failedMotions("elect","trade",true)>=maxAttempts {
				return Action{}
			}
			target:=w.me()
			if w.deadlocked()&&len(p.Residents)>0 {
				target=p.Residents[0]
			}
			return Action{Proposals: []Proposal{{Kind: "elect",Plot: p.ID,Key: "trade",Target: target}}}
		}
		if !w.quotaAcceptable(p.Rules["quota"])&&w.quotaMotions()<2&&w.btQuotaCanPropose() {
			in:=Proposal{Kind: "policy",Plot: p.ID,Key: "quota",Rule: Rule{Mode: "limited",Amount: float64(w.fairQuota())}}
			if u,_,_:=w.weigh(in,slate{quota: in.Rule.Amount}); u>w.bar() {
				return Action{Proposals: []Proposal{in}}
			}
		}
	}
	if punish&&p.Rules["quota"].Mode=="limited" {
		last:= -1
		for _,id:=range p.Residents {
			if w.friend(id) {
				last=id
			}
		}
		holder,held:=p.Roles["justice"]
		if last==w.me()&&(!held||!w.friend(holder))&&w.failedMotions("elect","justice",true)<maxAttempts {
			return Action{Proposals: []Proposal{{Kind: "elect",Plot: p.ID,Key: "justice",Target: last}}}
		}
	}
	return w.table()
}

func (w*world) bar() float64 { return 0.6-0.5*w.t.Reform }

func (w*world) table() Action {
	var floor []int
	for _,id:=range w.plot.Residents {
		if w.friend(id) {
			floor=append(floor,id)
		}
	}
	if len(floor)==0||floor[(w.v.AbsoluteDay+w.plot.ID)%len(floor)]!=w.me() {
		return Action{}
	}
	grant:=w.standing("tokenAllocation").Amount
	best,most:=Proposal{},w.bar()
	for _,in:=range []Proposal{{Key: "harvestOrder",Rule: Rule{Mode: "ranked"}},{Key: "harvestOrder",Rule: Rule{Mode: "random"}},{Key: "tokenAllocation",Rule: Rule{Mode: "equal",Amount: grant}},{Key: "tokenAllocation",Rule: Rule{Mode: "restraint",Amount: grant,Limit: max(1,w.need)}},{Key: "tokenAllocation",Rule: Rule{Mode: "participation",Amount: grant,Limit: 1}}} {
		in.Kind,in.Plot="policy",w.plot.ID
		u,_,_:=w.weigh(in,slate{quota:-1})
		if c:=w.mem.W[in.Key+"="+in.Rule.Mode]; len(c)==2 {
			chance:=float64(c[0]+1)/float64(c[0]+c[1]+2)
			u *= math.Min(1,4*chance*chance)
		}
		if u>most&&!w.moot(in) {
			best,most=in,u
		}
	}
	if best.Kind=="" {
		return Action{}
	}
	return Action{Proposals: []Proposal{best}}
}

func (w*world) unruled(key string) Rule {
	s:=w.v.Settings
	switch key {
	case "harvestOrder":
		return Rule{Mode: "ranked"}
	case "tokenAllocation":
		return Rule{Mode: "equal",Amount: float64(s.VotingTokens)}
	case "threshold":
		return Rule{Mode: s.RuleThreshold,Amount: s.RuleFraction}
	}
	return Rule{Mode: "unlimited"}
}

func (w*world) standing(key string) Rule {
	if r,ok:=w.plot.Rules[key]; ok {
		return r
	}
	return w.unruled(key)
}

func (w*world) moot(in Proposal) bool {
	if w.standing(in.Key).Mode==in.Rule.Mode {
		return true
	}
	lost:=0
	for _,q:=range w.v.Proposals {
		if q==nil||q.Plot!=w.plot.ID||q.Input.Kind!=in.Kind||q.Input.Key!=in.Key {
			continue
		}
		switch q.Status {
		case "failed","tied","superseded","cancelled":
			if q.Input.Rule.Mode==in.Rule.Mode {
				lost++
			}
		default:
			return true
		}
	}
	return lost>=2
}

func (w*world) quotaMotions() int {
	if n,ok:=w.btQuotaMotions(); ok {
		return n
	}
	count:=0
	for _,q:=range w.v.Proposals {
		if q!=nil&&q.Plot==w.plot.ID&&q.Author==w.me()&&q.Input.Kind=="policy"&&q.Input.Key=="quota" {
			count++
		}
	}
	return count
}

type ballot struct {
	id,choice string
	k float64
	rule bool
}

type slate struct {
	backed map[string]int
	quota float64
	tooTight bool
}

func (w*world) weigh(in Proposal,s slate) (float64,float64,bool) {
	yes,stake,power,change:=false,stakeRule,0.,0.
	switch in.Kind {
	case "found":
		yes,stake=true,stakeFound
		change=w.learn*(w.worth("gov=on")-w.worth("gov="))
	case "dissolve":
		stake=stakeOffice
		change=w.learn*(w.worth("gov=")-w.worth("gov=on"))
	case "elect":
		stake=stakeOffice
		if in.Key=="justice" {
			stake=stakeJustice
		}
		yes=s.backed[in.Key]>=0&&in.Target==s.backed[in.Key]
	case "revoke":
		stake=stakeOffice
		if !w.friend(in.Target) {
			return 0,0,false
		}
	case "policy","repeal":
		r,enact:=in.Rule,in.Kind=="policy"
		if !enact {
			r=w.unruled(in.Key)
		}
		fade:=1.
		if from,to:=w.state(in.Key,w.standing(in.Key)),w.state(in.Key,r); w.learn>0&&to!=from {
			fade=1/(1+float64(w.mem.B[in.Key])/4)
			change=w.learn*(w.worth(to)-w.worth(from))
			if e:=w.mem.X[to]; e==nil||e.N==0 {
				change += 0.2*fade
			}
		}
		change += wNovelty*(w.t.Reform-0.5)*fade
		switch in.Key {
		case "quota":
			power= -0.4
			if r.Mode=="limited" {
				yes,power=r.Amount==s.quota,0.4
			} else {
				yes=s.tooTight&&(!enact||s.quota<0)
			}
			if enact||yes {
				stake=stakeQuota
			}
		case "harvestOrder":
			power= -0.3
			if r.Mode=="ranked" {
				yes,power=enact,0.3
			}
		case "tokenAllocation":
			power=1
			if r.Mode=="equal" {
				yes,power=enact,-1
			}
		case "threshold":
			change += (1-2*w.t.Reform)*(r.Amount-w.standing(in.Key).Amount)
		}
	default:
		return 0,0,false
	}
	u:= -stake
	if yes {
		u=stake
	}
	return u+wIdeology*power*(2*w.t.Hierarchy-1)+change,stake,true
}

func (w*world) vote() Action {
	p:=w.plot
	open:=w.v.Proposals[:0:0]
	for _,q:=range w.v.Proposals {
		if q!=nil&&q.Status=="open"&&q.Plot==p.ID {
			open=append(open,q)
		}
	}
	if len(open)==0||w.v.Self.VotingTokens<=0 {
		return Action{}
	}
	s:=slate{backed: map[string]int{},quota:-1}
	for _,role:=range []string{"trade","justice"} {
		s.backed[role]= -1
		holder,held:=p.Roles[role]
		held=held&&p.Government
		if held&&w.friend(holder) {
			continue
		}
		focal:=role=="trade"&&w.deadlocked()
		best,bestFriend:= -1,false
		for _,q:=range open {
			if q.Input.Kind!="elect"||q.Input.Key!=role {
				continue
			}
			t:=q.Input.Target
			m:=standForTrade&&!focal&&w.friend(t)
			if held&&!m {
				continue
			}
			if best<0||(m&&!bestFriend)||(m==bestFriend&&t<best) {
				best,bestFriend=t,m
			}
		}
		s.backed[role]=best
	}
	for _,q:=range open {
		if q.Input.Kind=="policy"&&q.Input.Key=="quota"&&w.quotaAcceptable(q.Input.Rule) {
			if s.quota<0||q.Input.Rule.Amount<s.quota {
				s.quota=q.Input.Rule.Amount
			}
		}
	}
	current:=p.Rules["quota"]
	s.tooTight=w.btQuotaTooTight(current)
	t,met:=w.t,false
	var ballots []ballot
	for _,q:=range open {
		u,stake,ok:=w.weigh(q.Input,s)
		if in:=q.Input; w.learn>0&&(in.Kind=="policy"||in.Kind=="repeal") {
			if w.mem.B==nil {
				w.mem.B=map[string]int{}
			}
			w.mem.B[in.Key]++
			met=true
		}
		k,rule:=math.Abs(u),q.Input.Kind=="policy"||q.Input.Kind=="repeal"
		if !ok||k<0.08||rule&&!voteRules {
			continue
		}
		turnout:=0.3+0.6*t.Commitment+0.8*k
		if stake>=0.5 {
			turnout=1
		}
		if w.r.f()>=turnout||w.r.f()<(1-t.Precision)*math.Exp(-k/0.35) {
			continue
		}
		b:=ballot{q.ID,"no",k,rule}
		if w.r.f()<1/(1+math.Exp(-u*steep/(2*math.Max(1-t.Precision,1e-9)))) {
			b.choice="yes"
		}
		ballots=append(ballots,b)
	}
	sort.SliceStable(ballots,func(i,j int) bool { return ballots[i].k>ballots[j].k })
	w.btPrioritizeAgenda(ballots)
	a:=Action{}
	spare,weight:=w.v.Self.VotingTokens,0.
	for _,b:=range ballots {
		if spare<=0 {
			break
		}
		a.OrderedVotes=append(a.OrderedVotes,VoteChoice{Proposal: b.id,Choice: b.choice,Tokens: 1})
		spare--
		if b.rule {
			weight += b.k
		}
	}
	if weighTokens&&weight>0 {
		commit:=float64(spare)*(0.5+0.5*t.Precision)
		for i,b:=range ballots[:len(a.OrderedVotes)] {
			if n:=min(spare,int(commit*b.k/weight+0.5)); b.rule {
				a.OrderedVotes[i].Tokens += n
				spare -= n
			}
		}
	}
	if met {
		a.Memory=remember(w.mem)
	}
	return a
}

func (w*world) reserve() int {
	if w.closing() {
		return 0
	}
	if keep,active:=w.btReserve(); active {
		return keep
	}
	if w.defending(false) {
		return w.v.Settings.PersonalCapacity
	}
	if _,seated:=w.tradeRep(); !seated&&w.v.Day<=seedingDays {
		return w.v.Settings.PersonalCapacity
	}
	return reserveMeals*w.need
}

func (w*world) repTarget() int {
	return int(repFillTarget*float64(w.v.Settings.RepresentativeCapacity))
}

func (w*world) transfer() Action { a:=w.carrots(); a.Orders=w.rulings(punish); return a }

func (w*world) rulings(on bool) []Order {
	if id,ok:=w.plot.Roles["justice"]; !on||!ok||id!=w.me()||!w.plot.Government {
		return nil
	}
	rung:=min(2,int(4*(0.5*w.t.Commitment+0.4*w.t.Altruism+0.2*w.t.Hierarchy-0.15))-1)
	cases:=append(w.v.SanctionCases[:0:0],w.v.SanctionCases...)
	sort.Slice(cases,func(i,j int) bool { return cases[i].Evidence<cases[j].Evidence })
	var out []Order
	for _,c:=range cases {
		if rung<0||len(out)>=8||float64(len(out)+1)*w.v.Settings.JusticeCost>w.freeMind() {
			break
		}
		if w.typeCode()==typeInward&&w.mate(c.Target) {
			continue
		}
		o:=Order{Kind: "sanction",Plot: w.plot.ID,Target: c.Target,Evidence: c.Evidence,Sanction: []string{"warning","fine","lastPlace"}[rung]}
		if rung==1 {
			o.Amount=c.Amount
		}
		out=append(out,o)
	}
	return out
}

func (w*world) carrots() Action {
	rep,seated:=w.tradeRep()
	if !seated {
		return Action{}
	}
	if rep==w.me() {
		if gift:=w.relief(); gift!=nil {
			return Action{Gift: gift}
		}
		if gift:=w.care(); gift!=nil {
			return Action{Gift: gift}
		}
		return Action{}
	}
	if w.lastDay()||w.defending(false)||w.btActive() {
		return Action{}
	}
	if !w.planner(rep)&&w.glutton(rep) {
		return Action{}
	}
	held:=w.publicFood([]int{rep})[rep]
	deficit:=w.repTarget()-held
	spare:=w.v.Self.Food-w.meal()-min(w.reserve(),w.need)
	if deficit<=0||spare<=0 {
		return Action{}
	}
	donors:=0
	for _,id:=range w.plot.Residents {
		if id!=rep&&w.planner(id) {
			donors++
		}
	}
	gave,share:=0.,w.t.Commitment
	for i:=range w.v.Actions {
		if e:= &w.v.Actions[i]; e.AbsoluteDay<w.v.AbsoluteDay&&e.Kind=="donation"&&e.Plot==w.plot.ID {
			gave++
		}
	}
	if gave>0 {
		share *= 1-w.t.Reciprocity*(1-gave/float64(w.n-1))
	}
	part:=w.portion((deficit+max(1,donors)-1)/max(1,donors),share)
	return Action{Donate: min(spare,part)}
}

type giver struct {
	id,plot,spare int
	planner bool
}

type blighted struct {
	plot,need,rep int
	dear bool
}

func (w*world) relief()*Offer {
	v:=w.v
	var targets []blighted
	var givers []giver
	var reps []int
	for i:=range v.Plots {
		p:= &v.Plots[i]
		if rep,ok:=p.Roles["trade"]; ok&&p.Government {
			reps=append(reps,rep)
		}
	}
	food:=w.publicFood(reps)
	refuted:=w.refutedFirstTargets()
	for i:=range v.Plots {
		p:= &v.Plots[i]
		rep,ok:=p.Roles["trade"]
		if !ok||!p.Government {
			continue
		}
		g:=giver{id: rep,plot: p.ID,spare: max(0,food[rep]-w.need),planner: w.open(rep)}
		if !g.planner&&(w.typeOf(rep)==typeInward||refuted[rep]) {
			g.spare=0
		}
		givers=append(givers,g)
		if p.CropEvent=="blight"&&p.AidNeeded>0 {
			strangers:=0
			for _,id:=range p.Residents {
				if !w.mate(id) {
					strangers++
				}
			}
			dear:=w.t.Parochialism*float64(strangers)<=0.5*float64(len(p.Residents))
			targets=append(targets,blighted{plot: p.ID,need: p.AidNeeded,rep: rep,dear: dear})
		}
	}
	if len(targets)==0 {
		return nil
	}
	if !planRelief||!w.open(w.me()) {
		for _,t:=range targets {
			if amount:=min(v.Self.Food-w.need,t.need); t.plot!=w.plot.ID&&t.dear&&amount>0 {
				return&Offer{To: t.rep,Amount: amount}
			}
		}
		return nil
	}
	sort.Slice(givers,func(i,j int) bool { return givers[i].id<givers[j].id })
	choice:=w.chooseRelief(givers,targets)
	mine:= -1
	for i,g:=range givers {
		if g.id==w.me() {
			mine=i
		}
	}
	if mine<0||choice[mine]<0 {
		return nil
	}
	t:=targets[choice[mine]]
	left:=t.need
	for i:=0; i<mine; i++ {
		if givers[i].planner&&choice[i]==choice[mine] {
			left -= min(givers[i].spare,left)
		}
	}
	amount:=min(left,givers[mine].spare,v.Self.Food-w.need)
	if amount<=0 {
		return nil
	}
	return&Offer{To: t.rep,Amount: amount}
}

func reliefPlan(givers []giver,targets []blighted) []int {
	choice:=make([]int,len(givers))
	foreign:=make([]int,len(targets))
	var ours []int
	for i,g:=range givers {
		choice[i]= -1
		if g.planner {
			if g.spare>0 {
				ours=append(ours,i)
			}
			continue
		}
		for j,t:=range targets {
			if t.plot!=g.plot {
				foreign[j] += min(g.spare,t.need)
				break
			}
		}
	}
	if len(ours)==0 {
		return choice
	}
	score:=func(pick []int) (model,robust,sent int) {
		sum:=make([]int,len(targets))
		for n,i:=range ours {
			if pick[n]>=0 {
				sum[pick[n]] += givers[i].spare
			}
		}
		for j,t:=range targets {
			delivered:=min(sum[j],t.need)
			sent += delivered
			if delivered+foreign[j]>=t.need {
				model += t.need
			}
			if delivered>=t.need {
				robust += t.need
			}
		}
		return
	}
	plans:=1
	for range ours {
		plans *= len(targets)+1
		if plans>planLimit {
			break
		}
	}
	best:=make([]int,len(ours))
	for n:=range best {
		best[n]= -1
	}
	if plans<=planLimit {
		pick:=append([]int(nil),best...)
		bm,br,bs:=score(pick)
		for {
			n:=0
			for n<len(pick) {
				pick[n]++
				if pick[n]<len(targets)&&targets[pick[n]].plot==givers[ours[n]].plot {
					pick[n]++
				}
				if pick[n]<len(targets) {
					break
				}
				pick[n]= -1
				n++
			}
			if n==len(pick) {
				break
			}
			m,r,s:=score(pick)
			if m>bm||(m==bm&&r>br)||(m==bm&&r==br&&s<bs) {
				bm,br,bs=m,r,s
				copy(best,pick)
			}
		}
	} else {
		order:=make([]int,len(targets))
		for j:=range order {
			order[j]=j
		}
		sort.SliceStable(order,func(a,b int) bool { return targets[order[a]].need<targets[order[b]].need })
		for _,j:=range order {
			left:=targets[j].need-foreign[j]
			var taken []int
			free:=make([]int,0,len(ours))
			for n:=range ours {
				if best[n]<0&&givers[ours[n]].plot!=targets[j].plot {
					free=append(free,n)
				}
			}
			sort.SliceStable(free,func(a,b int) bool { return givers[ours[free[a]]].spare>givers[ours[free[b]]].spare })
			for _,n:=range free {
				if left<=0 {
					break
				}
				left -= givers[ours[n]].spare
				taken=append(taken,n)
			}
			if left<=0 {
				for _,n:=range taken {
					best[n]=j
				}
			}
		}
	}
	for n,i:=range ours {
		choice[i]=best[n]
	}
	return choice
}

func (w*world) care()*Offer {
	spare:=w.v.Self.Food-w.need
	if w.tail==tailCareReserve&&!w.lastDay() {
		spare=min(spare,max(0,w.v.Self.Food-max(w.need,w.repTarget())))
	}
	if spare<=0 {
		return nil
	}
	threshold,fill:=w.need,2*w.need
	if w.defending(false) {
		threshold,fill=w.v.Settings.PersonalCapacity/2,w.v.Settings.PersonalCapacity
	}
	food:=w.publicFood(w.mates)
	best:= -1
	for _,id:=range w.mates {
		f,ok:=food[id]
		if id==w.me()||!ok||f>=threshold {
			continue
		}
		if best<0||f<food[best] {
			best=id
		}
	}
	if best<0 {
		return nil
	}
	return&Offer{To: best,Amount: min(spare,fill-food[best])}
}

func (w*world) eat() Action {
	food:=w.v.Self.Food
	meal:=min(food,w.meal())
	keep:=w.reserve()
	if w.iAmRep()&&!w.closing() {
		keep=max(keep,w.repTarget())
	}
	extra:=max(0,food-meal-keep)
	return Action{Eat: meal+extra,Think: signedThink(w.freeMind(),w.typeCode()+typeCodes*w.team)}
}

func signedThink(free float64,code int) float64 {
	const span=familyMod*100
	tail:=int64(code*familyMod+familyMark)
	units:=int64(math.Round(free*1e6))
	marked:=(units-tail)/span*span+tail
	if units<tail||marked<=0 {
		return free
	}
	return float64(marked)/1e6
}

func readSignature(amount float64) int {
	units:=int64(math.Round(amount*1e6))
	code:=int(units/familyMod%100)
	if units%familyMod!=familyMark||code%2==0||code>=typeCodes*teamMarks {
		return 0
	}
	return code
}

func (w*world) btPrioritizeAgenda(ballots []ballot) {
	if w.bt.Agenda!=1||w.bt.Politics!=0||w.v.Phase!="voting"||w.plot==nil||!w.plot.Government||w.learn!=0||len(w.mem.X)!=0||w.t!=plannerConfig().Pop[0].Mean {
		return
	}
	if _,seated:=w.tradeRep(); seated {
		return
	}
	preferred:=map[string]bool{}
	for _,p:=range w.v.Proposals {
		if p!=nil&&p.Status=="open"&&p.Plot==w.plot.ID&&p.Input.Kind=="elect"&&p.Input.Key=="trade"&&w.mate(p.Input.Target) {
			preferred[p.ID]=true
		}
	}
	if len(preferred)==0 {
		return
	}
	for first:=0; first<len(ballots); {
		last:=first+1
		for last<len(ballots)&&ballots[last].k==ballots[first].k {
			last++
		}
		group:=ballots[first:last]
		sort.SliceStable(group,func(i,j int) bool {
			a:=group[i].choice=="yes"&&preferred[group[i].id]
			b:=group[j].choice=="yes"&&preferred[group[j].id]
			return a&&!b
		})
		first=last
	}
}

type btBridgeReceipt struct {
	Event int `json:"e"`
	From int `json:"f"`
	Amount int `json:"a"`
}

type btBridgeMemory struct {
	Month int `json:"m"`
	Plot int `json:"p"`
	ReceivedDay int `json:"d"`
	Credit int `json:"c"`
	Receipts []btBridgeReceipt `json:"r"`
}

func (w*world) btBridgeTransfer(a Action) Action { return a }

func (w*world) btBridgeThink(a Action) Action { return a }

type btConfig struct {
	Outside int
	Reserve int
	Harvest int
	Rank int
	Ballot int
	Politics int
	Agenda int
	Nutrition int
	Placement int
	Anchors int
	Bridge int
	Terminal int
	Quota int
	Weather float64
}

type btMemory struct {
	Month int `json:"m"`
	Plot int `json:"p"`
	Day int `json:"d"`
}

func decideBT(v View,bt btConfig,cfg Config) (a Action) {
	defer func() {
		if recover()!=nil {
			a=fallback(&v)
		}
	}()
	w:=newWorld(&v)
	w.plus=plusMealCycle|plusOffice|plusCoalitionRank|plusOutsideDefence
	w.coherentCache=true
	w.bt=bt
	if bt.Reserve==0 {
		w.mem.BT=nil
	}
	if bt.Bridge==0 {
		w.mem.Bridge=nil
	}
	if bt.Terminal==0||w.need!=2||v.Settings.BodyCapacity!=2 {
		w.mem.Bodies=nil
	}
	if bt.Quota==0||w.need!=2||v.Settings.ProductiveCapacity>0||w.rate<=0 {
		w.mem.Quota=nil
	}
	fresh:=w.born(cfg)
	a=w.act()
	if fresh&&a.Memory==nil {
		a.Memory=remember(w.mem)
	}
	return a
}

func (w*world) btActive() bool { return false }

func (w*world) btStartHarvest() {}

func (w*world) btDefensiveRequest(room,survive int) int { return room }

func (w*world) btHarvestMemory(a Action) Action { return a }

func (w*world) btReserve() (int,bool) { return 0,false }

func (w*world) btOutside(outside int,beforeHarvest bool) (bool,bool) {
	if aid:=w.btConditionalAid(); aid>0 {
		t,failed:=w.btReliefFails(float64(min(w.plot.Capacity,w.stock+1)),float64(outside),aid,beforeHarvest)
		return failed&&t<=defendHorizon&&t<w.daysLeft()-1,true
	}
	return false,false
}

func (w*world) btConditionalAid() int {
	if w.plot==nil||w.v.Self.Plot<0||w.v.Self.Plot>=len(w.v.Plots) {
		return 0
	}
	p:=w.v.Plots[w.v.Self.Plot]
	if p.CropEvent!="blight"||p.AidNeeded<=0 {
		return 0
	}
	return p.AidNeeded
}

func (w*world) btReliefFails(stock,demand float64,aid int,beforeHarvest bool) (int,bool) {
	capacity:=float64(w.plot.Capacity)
	t:=0
	if !beforeHarvest {
		stock=math.Min(capacity,stock+float64(aid))
		stock=math.Min(capacity,stock*(1+w.rate))
		t=1
	}
	for ; t<w.daysLeft(); t++ {
		stock -= demand
		if stock<=0 {
			return t,true
		}
		if beforeHarvest&&t==0 {
			stock=math.Min(capacity,stock+float64(aid))
		}
		stock=math.Min(capacity,stock*(1+w.rate))
	}
	return 0,false
}

func (w*world) btCycle(a Action) Action { return a }

func (w*world) btFairHarvest(a Action) Action { return a }

const btLoadAnchors=4

// Funding2 锚点方案。可优化时另存发起人与普通出资者的精确份额。
type btLoadPlan struct {
	funding *btFundingPledges
	berths []int
	anchors []bool
	founders []int
	population int
	anchorCount int
}

func btLoadFinite(x float64) bool { return !math.IsNaN(x)&&!math.IsInf(x,0) }

// Funding2 优先构造符合真实投票扣费的低锚点计划，再回退原四锚。
func (w *world) btLoadPlan() (*btLoadPlan, bool) {
	anchors := btLoadAnchors
	if w.bt.Anchors != 0 {
		anchors = w.bt.Anchors
	}
	if k, funding := w.btOptimizedFunding(); funding != nil {
		if plan, ok := w.btLoadPlanWith(k, funding); ok {
			return plan, true
		}
	}
	return w.btLoadPlanWith(anchors, nil)
}

// 两种方案共用本函数核对每地锚点和发起人的入场顺序。
func (w *world) btLoadPlanWith(anchors int, funding *btFundingPledges) (*btLoadPlan, bool) {
	v := w.v
	if (funding == nil && anchors < 4) || anchors < 1 || anchors > 6 {
		return nil, false
	}
	if w.bt.Placement >= 2 && !w.btPlacementStatic() {
		return nil, false
	}
	if w.bt.Placement == 0 || v.Day != 1 || w.learn != 0 || w.bt.Weather != 0 || v.Settings.ProductiveCapacity != 0 || v.Settings.DailyGrowthPercent <= 0 || v.Settings.CapacityPerAgent <= 0 || v.Settings.Copies <= 0 || v.Settings.Plots != len(v.Plots) || w.index < 0 || w.index >= v.Settings.Copies || !btLoadFinite(w.t.Commitment) || w.t.Commitment < 1-1e-9 {
		return nil, false
	}
	name := strings.Fields(v.Self.Name)
	if len(name) < 2 {
		return nil, false
	}
	own, err := strconv.Atoi(name[len(name)-1])
	if err != nil || own < 1 || own-1 != w.index {
		return nil, false
	}
	total, positive := 0, 0
	maxInt := int(^uint(0) >> 1)
	for i, p := range v.Plots {
		if p.ID != i || p.Capacity < 0 || p.Capacity > maxInt-total {
			return nil, false
		}
		total += p.Capacity
		if p.Capacity > 0 {
			positive++
		}
	}
	if positive == 0 || v.Settings.Copies/anchors < positive || total%v.Settings.CapacityPerAgent != 0 {
		return nil, false
	}
	population := total / v.Settings.CapacityPerAgent
	if population < v.Settings.Copies {
		return nil, false
	}
	cost, vote, proposal, starting := v.Settings.GovernmentCost, v.Settings.VoteCost, v.Settings.ProposalCost, v.Settings.StartingMind
	if funding == nil && (!btLoadFinite(cost) || cost <= 0 || !btLoadFinite(vote) || vote < 0 || !btLoadFinite(proposal) || proposal < 0 || !btLoadFinite(starting) || starting+1e-9 < math.Ceil(100*cost/float64(anchors))/100+vote+proposal) {
		return nil, false
	}
	p := &btLoadPlan{funding: funding, berths: make([]int, v.Settings.Copies), anchors: make([]bool, v.Settings.Copies), founders: make([]int, len(v.Plots)), population: population, anchorCount: anchors}
	counts := make([]int, len(v.Plots))
	for i := range p.founders {
		p.founders[i] = -1
	}
	firstFloating := v.Settings.Copies
	for i := range p.berths {
		b := w.berth(i, nil)
		if b < 0 || b >= len(v.Plots) || v.Plots[b].Capacity <= 0 {
			return nil, false
		}
		p.berths[i] = b
		if counts[b] == 0 {
			p.founders[b] = i
		}
		p.anchors[i] = counts[b] < anchors
		if !p.anchors[i] && i < firstFloating {
			firstFloating = i
		}
		counts[b]++
	}
	for i, plot := range v.Plots {
		if plot.Capacity <= 0 {
			continue
		}
		if counts[i] < anchors || p.founders[i] >= firstFloating {
			return nil, false
		}
	}
	return p, true
}

func (w*world) btPlacement(originalChoice int) int {
	if w.v.Phase!="placement"||w.v.Self.Plot>=0||!w.v.Self.Alive {
		return originalChoice
	}
	plan,ok:=w.btLoadPlan()
	if !ok||originalChoice!=plan.berths[w.index]||plan.anchors[w.index] {
		return originalChoice
	}
	seen,ids:=0,make(map[int]bool)
	for _,p:=range w.v.Plots {
		for _,id:=range p.Residents {
			if id<0||id==w.me()||ids[id] {
				return originalChoice
			}
			ids[id]=true
			seen++
		}
	}
	if seen>=plan.population {
		return originalChoice
	}
	if w.bt.Placement>=2 {
		return w.btPlacementValue(originalChoice,plan.population,seen)
	}
	choice:=originalChoice
	best:=float64(w.v.Plots[choice].Capacity)/float64(1+len(w.v.Plots[choice].Residents))
	for i,p:=range w.v.Plots {
		if p.Capacity<=0 {
			continue
		}
		score:=float64(p.Capacity)/float64(1+len(p.Residents))
		if score>best {
			choice,best=i,score
		}
	}
	return choice
}

// Funding2 首日质押。按发起人和其他出资者各自的资金约束设置数额。
func (w *world) btPlacementPledge(originalAmount float64) float64 {
	if w.v.Phase != "pledges" || w.plot == nil || w.plot.Government {
		return originalAmount
	}
	plan, ok := w.btLoadPlan()
	if !ok {
		return originalAmount
	}
	if !plan.anchors[w.index] {
		return 0
	}
	home := plan.berths[w.index]
	if w.v.Self.Plot != home {
		return originalAmount
	}
	share := math.Ceil(100*w.v.Settings.GovernmentCost/float64(plan.anchorCount)) / 100
	founder := plan.founders[home] == w.index
	if plan.funding != nil {
		amount := plan.funding.other
		if founder {
			amount = plan.funding.founder
		}
		share = float64(amount) / 1e6
	}
	budget := w.freeMind() - w.v.Settings.VoteCost
	if founder {
		budget -= w.v.Settings.ProposalCost
	}
	if !btLoadFinite(budget) || budget <= 0 {
		return 0
	}
	return math.Min(share, budget)
}

type btPlaceOpportunity struct {
	food,score float64
	feasible bool
}

type btPlaceModel struct {
	food,weather,capacityShare,trendShare []float64
	remaining,minimumFood,foodReward,thinkReward float64
}

func (w*world) btPlacementStatic() bool {
	s:=w.v.Settings
	if w.bt.Placement<2||w.bt.Placement>6||s.Days<1||s.Days>366||s.DailyFood<1||!btLoadFinite(s.BodyCapacity)||s.BodyCapacity<=0||!btLoadFinite(s.MindCapacity)||s.MindCapacity<=0||!btLoadFinite(s.OvereatingReward)||s.OvereatingReward<0||!btLoadFinite(s.ThinkingReward)||s.ThinkingReward<0||!btLoadFinite(s.WeatherPersistence)||s.WeatherPersistence<0||s.WeatherPersistence>1||len(s.WeatherRates)!=3 {
		return false
	}
	for _,rate:=range s.WeatherRates {
		if !btLoadFinite(rate)||rate<0 {
			return false
		}
	}
	for _,p:=range w.v.Plots {
		if p.Weather<0||p.Weather>=3 {
			return false
		}
	}
	return true
}

func btPlacementFoodBound(capacity,stock,growth,days int) (float64,bool) {
	if capacity<0||stock<0||stock>capacity||growth<=0||days<1||days>366 {
		return 0,false
	}
	if stock==0 {
		return 0,true
	}
	maxInt:=int(^uint(0)>>1)
	if stock>maxInt/growth {
		return 0,false
	}
	hundredths:=stock*growth
	grown:=min(capacity-stock,hundredths/100)
	first:=stock+grown
	if days==1 {
		return float64(first),true
	}
	remainder:=float64(hundredths-grown*100)/100
	if first==capacity {
		remainder=0
	}
	peak:=float64(capacity)*float64(growth)/(100+float64(growth))
	bound:=float64(first)+float64(days-1)*peak+remainder/(1+float64(growth)/100)
	return bound,btLoadFinite(bound)&&bound>=0
}

func (w*world) btPlacementModel(population,seen int) (*btPlaceModel,bool) {
	if !w.btPlacementStatic()||population<=seen||seen<0 {
		return nil,false
	}
	s:=w.v.Settings
	count,total:=0,0.
	for _,p:=range w.v.Plots {
		count += len(p.Residents)
		total += float64(p.Capacity)
	}
	if count!=seen||total<=0||!btLoadFinite(total) {
		return nil,false
	}
	m:= &btPlaceModel{food: make([]float64,len(w.v.Plots)),weather: make([]float64,len(w.v.Plots)),capacityShare: make([]float64,len(w.v.Plots)),trendShare: make([]float64,len(w.v.Plots)),remaining: float64(population-seen-1),minimumFood: math.Max(0,math.Floor(float64(s.Days)*float64(s.DailyFood)-s.BodyCapacity)+1),foodReward: s.OvereatingReward,thinkReward: s.ThinkingReward}
	if w.bt.Placement>=5 {
		m.remaining=0
	}
	rates,mean:=[3]float64{},0.
	for i,rate:=range s.WeatherRates {
		rates[i]=math.Min(rate,s.MindCapacity)
		mean += rates[i]/3
	}
	rho:=(3*s.WeatherPersistence-1)/2
	power,series:=rho,0.
	for k:=1; k<s.Days; k++ {
		series += power
		power *= rho
	}
	for i,p:=range w.v.Plots {
		if p.Stock==nil {
			return nil,false
		}
		bound,ok:=btPlacementFoodBound(p.Capacity,*p.Stock,s.DailyGrowthPercent,s.Days)
		if !ok {
			return nil,false
		}
		m.food[i]=bound
		q:=float64(p.Capacity)/total
		m.capacityShare[i]=q
		m.trendShare[i]=(float64(len(p.Residents))+q)/float64(seen+1)
		m.weather[i]=(rates[p.Weather]-mean)*series
		if !btLoadFinite(m.weather[i]) {
			return nil,false
		}
	}
	return m,true
}

func (m*btPlaceModel) opportunity(index,already int,trend bool,margin float64) (btPlaceOpportunity,bool) {
	shares:=m.capacityShare
	if trend {
		shares=m.trendShare
	}
	if index<0||index>=len(m.food)||already<0||margin<0 {
		return btPlaceOpportunity{},false
	}
	projected:=float64(already+1)+m.remaining*shares[index]+margin
	if projected<=0||!btLoadFinite(projected) {
		return btPlaceOpportunity{},false
	}
	food:=m.food[index]/projected
	score:=m.foodReward*food+m.thinkReward*m.weather[index]
	if !btLoadFinite(food)||!btLoadFinite(score) {
		return btPlaceOpportunity{},false
	}
	return btPlaceOpportunity{food: food,score: score,feasible: food+1e-9>=m.minimumFood},true
}

func btPlacementBetter(a,b btPlaceOpportunity) bool {
	if a.feasible!=b.feasible {
		return a.feasible
	}
	if !a.feasible {
		return a.food>b.food+1e-9
	}
	return a.score>b.score+1e-9
}

func (w*world) btPlacementValue(original,population,seen int) int {
	if original<0||original>=len(w.v.Plots) {
		return original
	}
	m,ok:=w.btPlacementModel(population,seen)
	if !ok {
		return original
	}
	originalValue,ok:=m.opportunity(original,len(w.v.Plots[original].Residents),false,0)
	if !ok {
		return original
	}
	originalTrend,ok:=m.opportunity(original,len(w.v.Plots[original].Residents),true,0)
	if !ok {
		return original
	}
	choice,best:=original,originalValue
	for i,p:=range w.v.Plots {
		if i==original||p.Capacity<=0 {
			continue
		}
		margin:=0.
		if w.bt.Placement==4||w.bt.Placement==6 {
			margin=1
		}
		value,valid:=m.opportunity(i,len(p.Residents),false,margin)
		if !valid {
			return original
		}
		if w.bt.Placement==3 {
			trend,valid:=m.opportunity(i,len(p.Residents),true,0)
			if !valid {
				return original
			}
			if !btPlacementBetter(value,originalValue)||!btPlacementBetter(trend,originalTrend) {
				continue
			}
		}
		if btPlacementBetter(value,best) {
			choice,best=i,value
		}
	}
	return choice
}

func (w*world) btPoliticalVote(a Action) Action {
	if w.bt.Politics==1 {
		return w.btUnusedNo(a)
	}
	if w.bt.Politics!=3||!w.btPoliticalSupported()||w.v.Phase!="voting"||w.plot==nil||!w.plot.Government||w.v.Day<=1||len(a.OrderedVotes)==0||len(a.Votes)!=0 {
		return a
	}
	grant,ok:=w.btPoliticalGrant()
	if !ok||w.v.Self.VotingTokens!=grant||w.v.Self.VotingWeight!=grant {
		return a
	}
	total, seen:=0, map[string]bool{}
	open:=map[string]bool{}
	for _, p:=range w.v.Proposals {
		if p==nil||p.Plot!=w.plot.ID||p.Status!="open" {
			continue
		}
		if p.Input.Kind=="found"||p.Input.Key=="tokenAllocation"||p.Closes!=w.v.AbsoluteDay||p.TallyBasis!="tokens"||p.FoundingFunding!=nil||!btPoliticalFinite(p.Fraction)||p.Fraction<=0||p.Fraction>1 {
			return a
		}
		open[p.ID]=true
	}
	for _, b:=range a.OrderedVotes {
		if !open[b.Proposal]||seen[b.Proposal]||b.Tokens<=0||b.Tokens>grant||total>grant-b.Tokens||(b.Choice!="yes"&&b.Choice!="no") {
			return a
		}
		seen[b.Proposal]=true
		total += b.Tokens
	}
	if total>grant {
		return a
	}
	ids, wallets:=w.btPoliticalMembers(len(a.OrderedVotes))
	if len(ids)<2 {
		return a
	}
	index:= -1
	for i, id:=range ids {
		if id==w.me() {
			index=i
		}
	}
	if index<0||math.Abs(wallets[w.me()]-w.freeMind())>1e-6||!btPoliticalPayable(w.freeMind(), len(a.OrderedVotes), w.v.Settings.VoteCost) {
		return a
	}
	for _, p:=range w.v.Proposals {
		if p==nil||p.Plot!=w.plot.ID||p.Status!="open" {
			continue
		}
		for _, id:=range ids {
			if p.Electorate[id]<=0||p.Votes[id]!=""||p.TokenSpends[id]!=0 {
				return a
			}
		}
	}
	offset:=(w.v.AbsoluteDay+w.plot.ID)%len(ids)
	rotated:=append(append([]int(nil), ids[offset:]...), ids[:offset]...)
	plan, valid:=btPackBallots(a.OrderedVotes, len(ids), grant)
	if !valid {
		return a
	}
	edges:=0
	for _, row:=range plan {
		edges += len(row)
	}
	if edges>=len(ids)*len(a.OrderedVotes) {
		return a
	}
	for i, id:=range rotated {
		if id!=w.me() {
			continue
		}
		row:=plan[i]
		tokens:=0
		for _, b:=range row {
			tokens += b.Tokens
		}
		if tokens>w.v.Self.VotingTokens||!btPoliticalPayable(w.freeMind(), len(row), w.v.Settings.VoteCost) {
			return a
		}
		a.OrderedVotes=row
		return a
	}
	return a
}

func (w*world) btUnusedNo(a Action) Action {
	if w.plot==nil||w.v.Phase!="voting" {
		return a
	}
	spare:=w.v.Self.VotingTokens
	for _, b:=range a.OrderedVotes {
		if b.Tokens<=0 {
			return a
		}
		spare -= b.Tokens
	}
	if spare<=0 {
		return a
	}
	eligible:=map[string]bool{}
	for _, p:=range w.v.Proposals {
		if p==nil||p.Status!="open"||p.Plot!=w.plot.ID||p.TallyBasis!="tokens" {
			continue
		}
		in:=p.Input
		if in.Kind=="dissolve"||(in.Kind=="elect"||in.Kind=="revoke")&&in.Key=="trade" {
			eligible[p.ID]=true
		}
	}
	for i, b:=range a.OrderedVotes {
		if b.Choice=="no"&&eligible[b.Proposal] {
			a.OrderedVotes=append([]VoteChoice(nil), a.OrderedVotes...)
			a.OrderedVotes[i].Tokens += spare
			return a
		}
	}
	return a
}

func btPoliticalFinite(x float64) bool { return !math.IsNaN(x)&&!math.IsInf(x, 0) }

func (w*world) btPoliticalSupported() bool {
	return w.bt.Politics>=2&&w.bt.Politics<=3&&w.bt.Agenda==0&&w.learn==0&&len(w.mem.X)==0&&w.t==plannerConfig().Pop[0].Mean&&w.bt.Quota==0&&w.bt.Bridge==0&&w.aid==aidNone&&!w.reliefTag&&!w.reliefRisk&&w.v.Settings.ProductiveCapacity<=0&&btPoliticalFinite(w.v.Settings.VoteCost)&&w.v.Settings.VoteCost>=1e-6&&btPoliticalFinite(w.v.Settings.MindCapacity)&&w.v.Settings.MindCapacity>0
}

func (w*world) btPoliticalGrant() (int, bool) {
	grant:=w.v.Settings.VotingTokens
	if r, ok:=w.plot.Rules["tokenAllocation"]; ok {
		if r.Mode!="equal"||!btPoliticalFinite(r.Amount)||r.Amount!=math.Trunc(r.Amount) {
			return 0, false
		}
		grant=int(r.Amount)
	}
	for _, p:=range w.v.Pending {
		if p.Plot==w.plot.ID&&p.Input.Key=="tokenAllocation" {
			return 0, false
		}
	}
	return grant, grant>0&&grant<=1000
}

func btPoliticalPayable(mind float64, n int, cost float64) bool {
	if !btPoliticalFinite(mind)||mind<0||!btPoliticalFinite(cost)||cost<1e-6||n<0 {
		return false
	}
	for i:=0; i<n; i++ {
		if math.Round(mind*1e6)/1e6+1e-7<cost {
			return false
		}
		mind=math.Round((mind-cost)*1e6)/1e6
	}
	return true
}

func btPackBallots(row []VoteChoice, n, grant int) ([][]VoteChoice, bool) {
	if n<1||n>10000||grant<1||grant>1000||len(row)==0 {
		return nil, false
	}
	total, seen:=0, map[string]bool{}
	for _, b:=range row {
		if b.Proposal==""||b.Tokens<1||b.Tokens>grant||total>grant-b.Tokens||seen[b.Proposal]||(b.Choice!="yes"&&b.Choice!="no") {
			return nil, false
		}
		seen[b.Proposal]=true
		total += b.Tokens
	}
	if total>grant {
		return nil, false
	}
	out:=make([][]VoteChoice, n)
	at, room:=0, grant
	for _, b:=range row {
		left:=n*b.Tokens
		for left>0 {
			if at>=n {
				return nil, false
			}
			take:=min(room, left)
			out[at]=append(out[at], VoteChoice{Proposal: b.Proposal, Choice: b.Choice, Tokens: take})
			left -= take
			room -= take
			if room==0 {
				at++
				room=grant
			}
		}
	}
	return out, true
}

func btPoliticalSignal(free float64, team int) (float64, bool) {
	if !btPoliticalFinite(free)||free<0||free>1e9||team<0||team>=teamMarks {
		return 0, false
	}
	const span int64=familyMod*100
	const period int64=4*span
	tail:=int64((typeReliefCost+typeCodes*team)*familyMod+familyMark)+span
	units:=int64(math.Floor(free*1e6+1e-7))
	if units<tail {
		return 0, false
	}
	value:=(units-tail)/period*period+tail
	x:=float64(value)/1e6
	return x, value>0&&x<=free+1e-12
}

func btPoliticalMarked(x float64, team int) bool {
	if !btPoliticalFinite(x)||x<=0||x>1e9 {
		return false
	}
	units:=int64(math.Round(x*1e6))
	return readSignature(x)==typeReliefCost+typeCodes*team&&units/(familyMod*100)%4==1
}

func (w*world) btPoliticalThink(a Action) Action {
	if !w.btPoliticalSupported()||w.lastDay()||w.v.Phase!="eating" {
		return a
	}
	if x, ok:=btPoliticalSignal(w.freeMind(), w.team); ok {
		a.Think=x
	} else if c:=readSignature(a.Think); c>0&&c%typeCodes==typeReliefCost&&int64(math.Round(a.Think*1e6))/(familyMod*100)%4==1 {
		a.Think=max(0., a.Think-1e-6)
	}
	return a
}

func (w*world) btPoliticalMembers(bills int) ([]int, map[int]float64) {
	wallets, count, marked:=map[int]float64{}, map[int]int{}, map[int]bool{}
	if w.v.Day<=1||w.plot==nil||!w.plot.Government {
		return nil, wallets
	}
	regeneration:=w.v.Plots[w.v.Self.Plot].Regeneration
	if !btPoliticalFinite(regeneration)||regeneration<0 {
		return nil, wallets
	}
	for _, e:=range w.v.Actions {
		if e.Month!=w.v.Month||e.Day!=w.v.Day-1||e.AbsoluteDay!=w.v.AbsoluteDay-1||e.Phase!="eating"||e.Kind!="think"||e.Actor<0 {
			continue
		}
		count[e.Actor]++
		marked[e.Actor]=btPoliticalMarked(e.Amount, w.team)
		if !btPoliticalFinite(e.Mind)||e.Mind<0||e.Mind>w.v.Settings.MindCapacity+1e-6 {
			marked[e.Actor]=false
		}
		wallets[e.Actor]=math.Round(math.Min(w.v.Settings.MindCapacity, e.Mind+regeneration)*1e6)/1e6
	}
	for _, e:=range w.v.Actions {
		if e.Month!=w.v.Month||e.Day!=w.v.Day||e.AbsoluteDay!=w.v.AbsoluteDay||e.Actor<0 {
			continue
		}
		switch e.Phase {
		case "harvest_order", "harvest", "pledges", "records", "record_pages", "proposals":
			if !btPoliticalFinite(e.Mind)||e.Mind<0||e.Mind>w.v.Settings.MindCapacity+1e-6 {
				marked[e.Actor]=false
			}
			wallets[e.Actor]=e.Mind
		}
	}
	ids, seen:=[]int{}, map[int]bool{}
	for _, id:=range w.plot.Residents {
		if seen[id] {
			return nil, map[int]float64{}
		}
		seen[id]=true
		if count[id]==1&&marked[id]&&btPoliticalPayable(wallets[id], bills, w.v.Settings.VoteCost) {
			ids=append(ids, id)
		}
	}
	sort.Ints(ids)
	return ids, wallets
}

type btQuotaMemory struct {
	Month int `json:"m"`
	Day int `json:"d"`
	Low int `json:"l,omitempty"`
	High int `json:"h,omitempty"`
	Tight bool `json:"t,omitempty"`
}

func (w*world) btQuotaTight() bool { return false }

func (w*world) btQuotaLevel() int { return 0 }

func (w*world) btQuotaClose(m*memory) {}

func (w*world) btQuotaCanPropose() bool { return true }

func (w*world) btQuotaTooTight(r Rule) bool { return r.Mode=="limited"&&!w.quotaAcceptable(r) }

func (w*world) btQuotaHarvest(request int) int { _, _=w.plot.Rules["quota"]; return request }

func (w*world) btQuotaTradeExempt() bool { return false }

func (w*world) btQuotaPropose(a Action) Action { return a }

func (w*world) btQuotaOrders(a Action) Action { return a }

func (w*world) btQuotaMotions() (int, bool) { return 0, false }

func (w*world) btRank(a Action) Action { return a }

func (w*world) btBroadBallot() bool { return false }

func (w*world) btScopeRank(a Action) Action { return a }

type btBodyMemory struct {
	Month int `json:"m"`
	Plot int `json:"p"`
	Day int `json:"d"`
	Body map[int]int `json:"b"`
}

func (w*world) btBodyClose(m*memory) {}

func (w*world) btTerminalTransfer(a Action) Action { return a }

func (w*world) btBerth(index int, bad map[int]bool) (int, bool) { return 0, false }

func (w*world) coalitionRank(a Action) Action {
	if w.plus&plusCoalitionRank==0||w.plot==nil||len(a.HarvestRanking)==0 {
		return a
	}
	breached:=map[int]bool{}
	for _, e:=range w.v.Actions {
		if e.Kind=="ration_breach"&&e.Plot==w.plot.ID {
			breached[e.Actor]=true
		}
	}
	order:=make([]int, 0, len(a.HarvestRanking))
	for _, breach:=range []bool{false, true} {
		for _, mate:=range []bool{true, false} {
			for _, id:=range a.HarvestRanking {
				if breached[id]==breach&&w.mate(id)==mate {
					order=append(order, id)
				}
			}
		}
	}
	a.HarvestRanking=order
	return a
}

func (w*world) coherentHarvest(day int) int {
	v:=w.v
	if w.plot==nil||day<v.AbsoluteDay-1||day>v.AbsoluteDay {
		return-1
	}
	monthDay:=v.Day-(v.AbsoluteDay-day)
	if monthDay<1 {
		return-1
	}
	members:=map[int]bool{}
	orders:=0
	for _, e:=range v.Actions {
		if e.AbsoluteDay!=day||e.Plot!=w.plot.ID||e.Kind!="harvest_order" {
			continue
		}
		if e.Month!=v.Month||e.Day!=monthDay||e.Phase!="harvest_order" {
			return-1
		}
		orders++
		if orders!=1||len(e.Members)==0 {
			return-1
		}
		for _, id:=range e.Members {
			if id<0||members[id] {
				return-1
			}
			members[id]=true
		}
	}
	if orders!=1 {
		return-1
	}
	for _, id:=range w.plot.Residents {
		if !members[id] {
			return-1
		}
	}
	seen:=map[int]bool{}
	outside:=0
	for _, e:=range v.Actions {
		if e.AbsoluteDay!=day||e.Plot!=w.plot.ID||e.Kind!="harvest" {
			continue
		}
		n:=int(e.Amount)
		if e.Month!=v.Month||e.Day!=monthDay||e.Phase!="harvest"||!members[e.Actor]||seen[e.Actor]||n<0||float64(n)!=e.Amount {
			return-1
		}
		seen[e.Actor]=true
		if !w.planner(e.Actor) {
			outside += n
		}
	}
	return outside
}

func (w*world) outsideDepletion(outside int, beforeHarvest bool) bool {
	if w.plus&plusOutsideDefence==0||outside<=0||w.v.Settings.ProductiveCapacity>0 {
		return false
	}
	if result, handled:=w.btOutside(outside, beforeHarvest); handled {
		return result
	}
	upper:=min(w.plot.Capacity, w.stock+1)
	t, fails:=w.failsIn(float64(upper), float64(outside), beforeHarvest)
	return fails&&t<=defendHorizon&&t<w.daysLeft()-1
}

func (w*world) mealCycle(a Action) Action {
	v:=w.v
	if w.plus&plusMealCycle==0||w.need!=2||v.Settings.BodyCapacity!=2||v.Self.Body!=2||a.Eat!=2||w.iAmRep()||w.plot==nil||v.Day>=v.Settings.Days-1||v.Self.Food<4||v.Self.Food+2>v.Settings.PersonalCapacity||w.stock<=0||w.reserve()!=4||w.defending(false) {
		return a
	}
	for _, p:=range v.Pending {
		if p.At>v.AbsoluteDay+1||p.Plot!=w.plot.ID||p.Input.Target!=w.me() {
			continue
		}
		in:=p.Input
		if in.Kind=="sanction"&&in.Sanction=="fine"&&in.Amount>0||in.Kind=="elect"&&in.Key=="trade" {
			return a
		}
	}
	a.Eat=1
	return a
}

type aidMode uint8

const (
	aidNone aidMode=iota
	aidTag
	aidSurplus
	aidTerminal
	typeAid =5
	typeReliefCost=7
)

func (w*world) aidThink(a Action) Action { return a }

func (w*world) mutualAid(a Action) Action { return a }

func (w*world) officeTokens(a Action) Action {
	if w.plus&plusOffice==0 {
		return a
	}
	spare:=w.v.Self.VotingTokens
	for _, b:=range a.OrderedVotes {
		spare -= b.Tokens
	}
	if spare<=0 {
		return a
	}
	eligible:=map[string]bool{}
	for _, p:=range w.v.Proposals {
		if p!=nil&&p.Status=="open"&&p.Plot==w.plot.ID&&(p.Input.Kind=="found"||p.Input.Kind=="elect"&&p.Input.Key=="trade") {
			eligible[p.ID]=true
		}
	}
	for i, b:=range a.OrderedVotes {
		if b.Choice=="yes"&&eligible[b.Proposal] {
			a.OrderedVotes[i].Tokens += spare
			return a
		}
	}
	return a
}

func plannerConfig() Config {
	return Config{Pop: []Archetype{{Name: "planner", Share: 1, Mean: Traits{Hierarchy: 0.5, Parochialism: 0, Precision: 1, Reform: 0.5, Altruism: 1, Commitment: 1}}}}
}

func (w*world) chooseRelief(givers []giver, targets []blighted) []int {
	return reliefPlan(givers, targets)
}

func (w*world) refutedFirstTargets() map[int]bool { return nil }

func (w*world) survivalCare(a Action) Action { return a }

type tailMode uint8

const (
	tailNone tailMode=iota
	tailReliefHarvest
	tailCareReserve
)

func (w*world) reliefHarvest(a Action) Action { return a }

const (
	plusMealCycle uint8=1<<iota
	plusOffice
	plusReliefEvidence
	plusSurvivalCare
	plusCoalitionRank
	plusOutsideDefence
)

// Funding2 计算成立资金。付费赞成票先抵扣，剩额再由质押补齐。
const btFundingDropouts=0

// Amounts are in engine millionths so each accepted Yes's actual debit and
// the pledge split agree with the governing settlement's integer ledger.
type btFundingPledges struct {
	founder, other int64
}

func btFundingMicros(x float64) (int64, bool) {
	if !btLoadFinite(x) || x < 0 || x > 100000 {
		return 0, false
	}
	n := math.Round(x * 1e6)
	return int64(n), math.Abs(x-n/1e6) <= 1e-12
}

// For k placed pledgers and at most b absent non-founders, s=k-b plan
// participants fund s paid Yes votes plus the residual pledge requirement.
// With one founder and s-1 equals, the two pledge caps are independent.
func btFundingMinimum(g, v, c, m int64, b int) (int, *btFundingPledges) {
	u0, u1 := m-c-v, m-v
	if g <= 0 || v <= 0 || c < 0 || u0 < 0 || u1 < 0 || b < 0 || b > 1 {
		return 0, nil
	}
	for k := b + 1; k < btLoadAnchors; k++ {
		s := int64(k - b)
		d := max(int64(0), g-s*v)
		if d > u0+(s-1)*u1 {
			continue
		}
		if s == 1 {
			return k, &btFundingPledges{founder: d}
		}
		p0 := min(u0, (d+s-1)/s)
		p1 := (d - p0 + s - 2) / (s - 1)
		if p1 <= u1 {
			return k, &btFundingPledges{founder: p0, other: p1}
		}
	}
	return 0, nil
}

func (w *world) btOptimizedFunding() (int, *btFundingPledges) {
	v := w.v
	s := v.Settings
	if w.bt.Placement != 1 || w.bt.Anchors != 0 || v.Day != 1 ||
		s.RuleThreshold != "tokens" || s.Growth != 0 || s.ProductiveCapacity != 0 ||
		s.DailyGrowthPercent <= 0 || s.VotingTokens < 1 || s.VotingTokens > 10000 {
		return 0, nil
	}
	g, gok := btFundingMicros(s.GovernmentCost)
	vote, vok := btFundingMicros(s.VoteCost)
	c, cok := btFundingMicros(s.ProposalCost)
	m, mok := btFundingMicros(s.StartingMind)
	if !gok || !vok || !cok || !mok || s.StartingMind > s.MindCapacity {
		return 0, nil
	}
	return btFundingMinimum(g, vote, c, m, btFundingDropouts)
}

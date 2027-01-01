package calculus

import "testing"

func TestRiddleFamilies(t *testing.T) {
	cases := []struct{ p problem; want string }{
		{ageRiddle(12,5),"12"},
		{proportionRiddle(3,5,4),"20"},
		{handshakeRiddle(8),"28"},
		{diceRiddle(7),"1/6"}, {diceRiddle(9),"1/9"},
		{areaRiddle(20),"44"},
		{speedRiddle(30,2),"40"},
		{workRiddle(3,6),"2"},
		{remainderRiddle(3,4,5),"25"},
		{coinRiddle(7,5),"7"},
		{pigeonRiddle(3),"25"},
		{growthRiddle(20,2),"18"},
		{digitRiddle(25,2),"9"},
		{inverseRiddle(7,3,4),"7"},
		{clockRiddle(3,30),"75"}, {clockRiddle(12,5),"55/2"},
	}
	for _, c := range cases {
		if c.p.answer.RatString() != c.want || c.p.explanation == "" {
			t.Fatalf("%q: got %s, want %s",c.p.expression,c.p.answer.RatString(),c.want)
		}
	}
	if len(riddleFamilies) != 14 { t.Fatal("missing family") }
	for _, f := range riddleFamilies {
		for range 100 {
			p := f.generate()
			a,ok := parseAnswer(p.answer.RatString())
			if !ok || a.Cmp(p.answer)!=0 || a.Sign()<0 || p.explanation=="" || p.expression=="" {
				t.Fatalf("%s: invalid problem: %+v",f.name,p)
			}
		}
	}
}

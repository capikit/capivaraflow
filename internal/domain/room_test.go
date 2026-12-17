package domain

import (
	"reflect"
	"testing"
)

func TestParseMentions(t *testing.T) {
	agents := []RoomParticipant{{ID: "a1", Name: "Astrinha"}, {ID: "a2", Name: "Claudinho"}}
	people := []RoomPerson{{ID: "u1", Name: "Ana Lima"}, {ID: "u2", Name: "Bruno"}}
	cases := []struct {
		text string
		want Mentions
	}{
		{"no mention here", Mentions{}},
		{"@all what now?", Mentions{All: true, Any: true}},
		{"@todos opinem", Mentions{All: true, Any: true}},
		{"@claudinho, criticize it.", Mentions{Agents: []string{"a2"}, Called: []string{"a2"}, Any: true}},
		{"what do you think, @claudinho?", Mentions{Agents: []string{"a2"}, Called: []string{"a2"}, Any: true}},
		{"@Claudinho @Astrinha, discutam", Mentions{Agents: []string{"a2", "a1"}, Called: []string{"a2", "a1"}, Any: true}},
		{"@Astrinha o que acha da proposta do @Claudinho?", Mentions{Agents: []string{"a1", "a2"}, Called: []string{"a1"}, Any: true}},
		{"@Astrinha and @Claudinho.", Mentions{Agents: []string{"a1", "a2"}, Called: []string{"a1"}, Any: true}},
		{"compare @Astrinha and @Claudinho", Mentions{Agents: []string{"a1", "a2"}, Any: true}},
		{"@AnaLima look; @ana again; @Bruno.", Mentions{People: []string{"u1", "u2"}, Any: true}},
		{"write to ana@example.com", Mentions{}},
		{"@nobody", Mentions{Any: true}},
	}
	for _, c := range cases {
		if got := ParseMentions(c.text, agents, people); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestValidRoomAgentName(t *testing.T) {
	for _, ok := range []string{"Astrinha", "agent_2", "gpt-5.5"} {
		if ValidRoomAgentName(ok) != nil {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "two words", "All", "todos", "@x", "-x"} {
		if ValidRoomAgentName(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

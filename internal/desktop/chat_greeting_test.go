package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestComposerGreeting(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	tt := ui.NewTester(a.View, 900, 800)
	greeting := a.t(composerGreetingKey(tt.Now().Local().Hour()))
	if _, ok := tt.Find(greeting); ok {
		t.Fatal("greeting is visible in an existing conversation")
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(0)
	heading, ok := tt.Find(greeting)
	if !ok {
		t.Fatal("new conversation greeting is missing")
	}
	input, ok := tt.Find("Message")
	if !ok || heading.Y+heading.H > input.Y {
		t.Fatal("greeting must appear above the input")
	}
}

func TestComposerGreetingKey(t *testing.T) {
	for _, tc := range []struct {
		name       string
		start, end int
		want       string
	}{
		{name: "overnight", start: 0, end: 4, want: "It's late—remember to take care of yourself."},
		{name: "early morning", start: 5, end: 8, want: "Morning, ready when you are"},
		{name: "morning", start: 9, end: 11, want: "Morning, how can I help?"},
		{name: "noon", start: 12, end: 13, want: "Noon break?"},
		{name: "afternoon", start: 14, end: 17, want: "Good afternoon! Leave the rest to me."},
		{name: "evening", start: 18, end: 22, want: "Evening, nice work today"},
		{name: "late night", start: 23, end: 23, want: "It's late—remember to take care of yourself."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for hour := tc.start; hour <= tc.end; hour++ {
				if got := composerGreetingKey(hour); got != tc.want {
					t.Errorf("hour %d: got %q, want %q", hour, got, tc.want)
				}
			}
		})
	}
}

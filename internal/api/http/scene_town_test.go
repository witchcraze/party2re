package http

import (
	"testing"
)

type divinationDraws []int

func (s *divinationDraws) Intn(int) int { v := (*s)[0]; *s = (*s)[1:]; return v }

func TestDivinationDrawsAndGreeting(t *testing.T) {
	for _, tc := range []struct {
		draws []int
		want  string
	}{
		{[]int{0, 0}, "勇者さん、今日の運勢は「大吉」。幸運を呼ぶのは黒色ですよ♪"},
		// Index 7 is the repeated 大吉; the last entries close both lists.
		{[]int{7, 26}, "勇者さん、今日の運勢は「大吉」。幸運を呼ぶのはパール色ですよ♪"},
		{[]int{21, 15}, "勇者さん、今日の運勢は「波乱の予感」。幸運を呼ぶのはワインレッド色ですよ♪"},
	} {
		draws := divinationDraws(tc.draws)
		if got := divination(draws.Intn, "勇者"); got != tc.want {
			t.Errorf("draws %v: got %q, want %q", tc.draws, got, tc.want)
		}
	}
}

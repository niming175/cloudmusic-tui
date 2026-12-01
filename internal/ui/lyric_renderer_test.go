package ui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/go-musicfox/go-musicfox/internal/configs"
	"github.com/go-musicfox/go-musicfox/internal/lyric"
)

func TestYRCWordTimings(t *testing.T) {
	line := lyric.YRCLine{Words: []lyric.YRCWord{
		{Word: "甲", StartTime: 0, EndTime: 500},
		{Word: "乙", StartTime: 500, EndTime: 1000},
		{Word: "丙", StartTime: 1000, EndTime: 1500},
	}}

	words, currentWord, playedWords := yrcWordTimings(line, 750)

	if currentWord != 1 {
		t.Errorf("current word = %d, want 1", currentWord)
	}
	if playedWords != 2 {
		t.Errorf("played words = %d, want 2", playedWords)
	}
	if words[0].state != wordStatePlayed || words[0].interpolation != 1 {
		t.Errorf("first word = %+v, want completed", words[0])
	}
	if words[1].state != wordStatePlaying || words[1].interpolation != 0.5 {
		t.Errorf("second word = %+v, want halfway playing", words[1])
	}
	if words[2].state != wordStateNotPlayed {
		t.Errorf("third word state = %v, want not played", words[2].state)
	}
}

func TestBuildYRCLineStringPreservesTextAndTranslation(t *testing.T) {
	previousConfig := configs.AppConfig
	configs.AppConfig = &configs.Config{}
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	line := lyric.YRCLine{
		Words:           []lyric.YRCWord{{Word: "甲", StartTime: 0, EndTime: 500}, {Word: "乙", StartTime: 500, EndTime: 1000}},
		TranslatedLyric: "translation",
	}

	rendered := (&LyricRenderer{}).buildYRCLineString(line, 100, true)
	if got, want := ansi.Strip(rendered), "甲乙 [translation]"; got != want {
		t.Errorf("visible lyric = %q, want %q", got, want)
	}
}

func TestEffectiveLyricLinesRespectsConfig(t *testing.T) {
	previousConfig := configs.AppConfig
	t.Cleanup(func() { configs.AppConfig = previousConfig })

	configs.AppConfig = &configs.Config{}
	if got := effectiveLyricLines(20); got != 5 {
		t.Errorf("default effectiveLyricLines(20) = %d, want 5", got)
	}
	if got := effectiveLyricLines(2); got != 0 {
		t.Errorf("tight effectiveLyricLines(2) = %d, want 0", got)
	}

	configs.AppConfig.Main.Lyric.Lines = 9
	if got := effectiveLyricLines(20); got != 9 {
		t.Errorf("configured effectiveLyricLines(20) = %d, want 9", got)
	}
	if got := effectiveLyricLines(6); got != 3 {
		t.Errorf("compact effectiveLyricLines(6) = %d, want 3", got)
	}
	if got := DynamicMenuLyricHeight(); got != 10 {
		t.Errorf("DynamicMenuLyricHeight() = %d, want 10", got)
	}
}

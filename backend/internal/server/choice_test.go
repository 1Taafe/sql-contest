package server

import (
	"strings"
	"testing"
)

func TestNormalizeChoiceOptions(t *testing.T) {
	single, serr := normalizeChoiceOptions([]choiceOption{
		{Text: "  один  "},
		{Text: "два", Correct: true},
	}, false)
	if serr != nil {
		t.Fatalf("unexpected error: %+v", serr)
	}
	if len(single) != 2 || single[0].Text != "один" || !single[1].Correct {
		t.Fatalf("unexpected normalized options: %+v", single)
	}

	multiple, serr := normalizeChoiceOptions([]choiceOption{
		{Text: "a", Correct: true},
		{Text: "b", Correct: true},
		{Text: "c"},
	}, true)
	if serr != nil || len(multiple) != 3 {
		t.Fatalf("multiple options rejected: %+v %+v", multiple, serr)
	}

	cases := []struct {
		name     string
		options  []choiceOption
		multiple bool
		code     string
	}{
		{"too few", []choiceOption{{Text: "a", Correct: true}}, false, "choice_options_required"},
		{"too many", make([]choiceOption, maxChoiceOptions+1), false, "choice_options_required"},
		{"empty text", []choiceOption{{Text: " ", Correct: true}, {Text: "b"}}, false, "choice_options_required"},
		{"duplicate", []choiceOption{{Text: "a", Correct: true}, {Text: " a "}}, false, "choice_duplicate_options"},
		{"too long", []choiceOption{{Text: strings.Repeat("я", maxChoiceOptionLen+1), Correct: true}, {Text: "b"}}, false, "choice_options_required"},
		{"no correct", []choiceOption{{Text: "a"}, {Text: "b"}}, true, "choice_correct_required"},
		{"single with two correct", []choiceOption{{Text: "a", Correct: true}, {Text: "b", Correct: true}}, false, "choice_single_correct"},
	}
	for _, tc := range cases {
		if _, serr := normalizeChoiceOptions(tc.options, tc.multiple); serr == nil || serr.code != tc.code {
			t.Errorf("%s: got %+v, want %s", tc.name, serr, tc.code)
		}
	}
}

func TestParseChoiceAnswer(t *testing.T) {
	got, ok := parseChoiceAnswer("[2,0,2]", 3, true)
	if ok {
		t.Fatalf("duplicates accepted: %v", got)
	}
	got, ok = parseChoiceAnswer("[2,0]", 3, true)
	if !ok || len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatalf("parse = %v, %v; want [0 2], true", got, ok)
	}
	for _, answer := range []string{"", "[]", "[3]", "[-1]", "not-json", "[0,1]"} {
		if _, ok := parseChoiceAnswer(answer, 3, false); ok {
			t.Errorf("single-choice answer %q accepted", answer)
		}
	}
	for _, answer := range []string{"", "[]", "[3]", "[-1]", "not-json"} {
		if _, ok := parseChoiceAnswer(answer, 3, true); ok {
			t.Errorf("multiple-choice answer %q accepted", answer)
		}
	}
}

func TestChoiceCorrect(t *testing.T) {
	options := []choiceOption{
		{Text: "a", Correct: true},
		{Text: "b"},
		{Text: "c", Correct: true},
	}
	for _, selected := range [][]int{{0, 2}, {2, 0}} {
		if !choiceCorrect(options, selected) {
			t.Errorf("%v rejected", selected)
		}
	}
	for _, selected := range [][]int{{0}, {0, 1, 2}, {1}, {}} {
		if choiceCorrect(options, selected) {
			t.Errorf("%v accepted", selected)
		}
	}
}

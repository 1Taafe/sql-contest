package server

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxChoiceOptions   = 100
	maxChoiceOptionLen = 1000
)

// choiceOption is one answer option of a choice task. Correct is disclosed
// only to staff: participants receive the options without it.
type choiceOption struct {
	Text    string `json:"text"`
	Correct bool   `json:"correct,omitempty"`
}

// normalizeChoiceOptions trims the option texts and checks that a choice task
// has distinct non-empty options and the right number of correct answers.
func normalizeChoiceOptions(options []choiceOption, multiple bool) ([]choiceOption, *solutionError) {
	if len(options) < 2 || len(options) > maxChoiceOptions {
		return nil, &solutionError{"choice_options_required", ""}
	}
	out := make([]choiceOption, len(options))
	seen := map[string]bool{}
	correct := 0
	for i, o := range options {
		text := strings.TrimSpace(o.Text)
		if text == "" || utf8.RuneCountInString(text) > maxChoiceOptionLen {
			return nil, &solutionError{"choice_options_required", ""}
		}
		if seen[text] {
			return nil, &solutionError{"choice_duplicate_options", ""}
		}
		seen[text] = true
		out[i] = choiceOption{Text: text, Correct: o.Correct}
		if o.Correct {
			correct++
		}
	}
	if correct == 0 {
		return nil, &solutionError{"choice_correct_required", ""}
	}
	if !multiple && correct != 1 {
		return nil, &solutionError{"choice_single_correct", ""}
	}
	return out, nil
}

// parseChoiceAnswer parses the JSON array of option indices submitted by a
// participant, returning the sorted, distinct indices.
func parseChoiceAnswer(answer string, optionCount int, multiple bool) ([]int, bool) {
	var selected []int
	if err := json.Unmarshal([]byte(answer), &selected); err != nil {
		return nil, false
	}
	if len(selected) == 0 || len(selected) > optionCount || (!multiple && len(selected) != 1) {
		return nil, false
	}
	seen := map[int]bool{}
	for _, n := range selected {
		if n < 0 || n >= optionCount || seen[n] {
			return nil, false
		}
		seen[n] = true
	}
	slices.Sort(selected)
	return selected, true
}

// choiceCorrect reports whether the selected options are exactly the correct ones.
func choiceCorrect(options []choiceOption, selected []int) bool {
	chosen := map[int]bool{}
	for _, n := range selected {
		chosen[n] = true
	}
	correct := 0
	for i, o := range options {
		if o.Correct {
			correct++
			if !chosen[i] {
				return false
			}
		} else if chosen[i] {
			return false
		}
	}
	return correct > 0 && correct == len(chosen)
}

package main

import (
	"io"
	"strings"
	"testing"
)

func TestPasswordRetries(t *testing.T) {
	inputs := []string{"short", "123456789012", "different", "abcdefghijkl", "abcdefghijkl"}
	var prompts []string
	got, err := promptPassword(io.Discard, func(prompt string) ([]byte, error) {
		prompts = append(prompts, strings.Fields(prompt)[0])
		if len(inputs) == 0 {
			return nil, io.EOF
		}
		v := inputs[0]
		inputs = inputs[1:]
		return []byte(v), nil
	})
	if err != nil || string(got) != "abcdefghijkl" || strings.Join(prompts, " ") != "Password Password Confirm Password Confirm" {
		t.Fatalf("prompts %v, err %v", prompts, err)
	}
}
func TestPasswordEOF(t *testing.T) {
	_, err := promptPassword(io.Discard, func(string) ([]byte, error) { return nil, io.EOF })
	if err != io.EOF {
		t.Fatal(err)
	}
}

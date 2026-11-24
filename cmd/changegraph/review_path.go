package main

import (
	"bufio"
	"io"
	"strings"
)

type sessionState int

const (
	sessionMissing sessionState = iota
	sessionReadable
	sessionBroken
)

type reviewStep int

const (
	stepUsage reviewStep = iota
	stepBrokenSession
	stepAsk
	stepOpen
	stepAnalyze
)

func reviewDecision(terminal bool, state sessionState, answer string, hasAnswer bool) reviewStep {
	if !terminal {
		return stepUsage
	}
	switch state {
	case sessionMissing:
		return stepAnalyze
	case sessionBroken:
		return stepBrokenSession
	case sessionReadable:
		if !hasAnswer {
			return stepAsk
		}
		switch answer {
		case "t", "tak", "y", "yes":
			return stepAnalyze
		case "n", "nie", "no", "":
			return stepOpen
		default:
			return stepAsk
		}
	default:
		return stepUsage
	}
}

func promptReview(terminal bool, state sessionState, in io.Reader, errOut io.Writer) (reviewStep, error) {
	hasAnswer := false
	answer := ""
	reader := bufio.NewReader(in)
	for {
		step := reviewDecision(terminal, state, answer, hasAnswer)
		if step != stepAsk {
			return step, nil
		}
		if _, err := io.WriteString(errOut, "Nowa analiza? [t/n] "); err != nil {
			return 0, err
		}
		line, err := reader.ReadString('\n')
		answer = strings.ToLower(strings.TrimSpace(line))
		hasAnswer = true
		if err != nil {
			next := reviewDecision(terminal, state, answer, true)
			if next != stepAsk {
				return next, nil
			}
			return 0, err
		}
	}
}
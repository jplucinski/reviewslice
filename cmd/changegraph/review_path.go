package main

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
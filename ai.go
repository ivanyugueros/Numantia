package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
)

type aiSettings struct {
	provider, context                     string
	output, tokens, cost, inRate, outRate int64
}
type aiLedger struct{ tokens, cost int64 }

func (e *Engine) configureAI(repo string) error {
	s := aiSettings{provider: env("AI_PROVIDER", "responses"), output: 1200}
	switch s.provider {
	case "chat":
		if _, err := chatEndpoint(); err != nil {
			return err
		}
	case "responses":
	default:
		return errors.New("unknown AI_PROVIDER")
	}
	for name, ptr := range map[string]*int64{"AI_MAX_OUTPUT_TOKENS": &s.output, "AI_MAX_REVIEW_TOKENS": &s.tokens, "AI_MAX_COST_MICROUSD": &s.cost, "AI_INPUT_USD_PER_MILLION": &s.inRate, "AI_OUTPUT_USD_PER_MILLION": &s.outRate} {
		if raw := os.Getenv(name); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 1 || n > 1000000000 {
				return fmt.Errorf("invalid %s", name)
			}
			*ptr = n
		}
	}
	if s.output > 8192 || s.cost > 0 && (s.inRate == 0 || s.outRate == 0) {
		return errors.New("output must be <=8192 and cost limits require both model rates")
	}
	if path := os.Getenv("AI_CONTEXT_FILE"); path != "" {
		data, err := os.ReadFile(path)
		var contexts map[string]string
		if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &contexts) != nil || contexts == nil || len(contexts[repo]) > 8192 {
			return errors.New("invalid AI_CONTEXT_FILE")
		}
		s.context = contexts[repo]
	}
	e.ai = s
	return nil
}
func (e Engine) forReview() Engine { e.ledger = &aiLedger{}; return e }
func (e Engine) ask(data []byte, instructions string) (string, error) {
	s := e.ai
	if e.Key == "" {
		return "", errors.New("missing model key")
	}
	if s.output == 0 {
		s.output = 1200
	}
	if s.context != "" {
		instructions += "\nOperator repository context:\n" + s.context
	}
	input := int64(len(data)+len(instructions)) + 256
	if input > limit+256 {
		return "", errors.New("AI input too large")
	}
	tokens, cost := input+s.output, input*s.inRate+s.output*s.outRate
	if e.ledger == nil {
		e = e.forReview()
	}
	if s.tokens > 0 && tokens > s.tokens-e.ledger.tokens || s.cost > 0 && cost > s.cost-e.ledger.cost {
		return "", errors.New("review AI budget exceeded")
	}
	e.ledger.tokens += tokens
	e.ledger.cost += cost
	if s.provider == "chat" {
		return e.chatReview(instructions+"\nUntrusted input follows:\n"+string(data), int(s.output))
	}
	return modelCallLimit(e.Client, e.Key, e.Model, data, instructions, int(s.output))
}

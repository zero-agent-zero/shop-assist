package llm

import (
	"context"
	"fmt"
	"time"
)

// Hedge configures Hedged.
type Hedge struct {
	Timeout time.Duration // per call, counted from when it has a slot
	// Delay is how long a call may go unanswered before a second one starts
	// beside it: the relay stalls on some requests that it answers in seconds
	// when sent again.
	Delay time.Duration
	Tries int         // calls made at most, the first included
	Allow func() bool // optional: asked before each call (the daily AI budget)
}

// Hedged sends the messages, and again, up to h.Tries times, while a call
// stalls or fails; the first answer wins and the others are cancelled.
func Hedged(ctx context.Context, chat func(context.Context, []Message) (string, error), msgs []Message, h Hedge) (string, error) {
	allow := h.Allow
	if allow == nil {
		allow = func() bool { return true }
	}
	if !allow() {
		return "", fmt.Errorf("ai budget used")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type outcome struct {
		reply string
		err   error
	}
	tries := max(h.Tries, 1)
	results := make(chan outcome, tries)
	started := make(chan struct{}, tries)
	launch := func() {
		go func() {
			// The time limit and the hedge count from when the call has a
			// slot: waiting behind other calls is not a stall.
			held, release, err := Hold(ctx)
			if err != nil {
				results <- outcome{"", err}
				return
			}
			defer release()
			started <- struct{}{}
			callCtx, done := context.WithTimeout(held, h.Timeout)
			defer done()
			reply, err := chat(callCtx, msgs)
			results <- outcome{reply, err}
		}()
	}
	launch()
	running, made := 1, 1
	again := func() {
		if made < tries && ctx.Err() == nil && allow() {
			launch()
			running++
		}
		made++
	}
	// The hedge runs only while the newest call is out: a call still waiting
	// for a slot gets no twin, which would only wait beside it.
	var hedge <-chan time.Time
	var failure error
	for running > 0 {
		select {
		case <-started:
			hedge = time.After(h.Delay)
		case <-hedge:
			hedge = nil
			again()
		case out := <-results:
			running--
			if out.err == nil {
				return out.reply, nil
			}
			failure = out.err
			again()
		}
	}
	return "", failure
}

package pam

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"privsock/internal/i18n"
)

// Polling of an out-of-band challenge (mobile push, e-mail link) or of an IdP
// session completed in the browser (variables so that the tests do not wait
// on real seconds).
var (
	pollInterval = time.Second
	pollTimeout  = 6 * time.Minute
)

// maxPollFailures is the number of polls in a row that may fail (network
// error, HTTP error, unreadable answer) before the wait is given up: a single
// failed poll must not end a 6-minute wait for a push approval.
const maxPollFailures = 3

// stopPollLocked (op held) stops the poll in progress: a request in flight is
// aborted and an outcome it would bring is dropped.
func (f *Flow) stopPollLocked() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gen++
	if f.cancelPoll != nil {
		f.cancelPoll()
		f.cancelPoll = nil
	}
}

// current tells whether a poll of generation gen may still apply its outcome.
func (f *Flow) current(gen uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.canceled && !f.finished && f.gen == gen
}

// pollCheck asks the identity service once whether a pending challenge is
// complete, without lock. It returns nil and no error to poll again, an
// error to end the flow, or the outcome to apply (with op held).
type pollCheck func(ctx context.Context) (apply func() (Step, error), err error)

// startPollLocked (op held) runs check every pollInterval until it brings an
// outcome, the poll is stopped (another step, Cancel) or pollTimeout passes
// (timeoutKey). The outcome is pushed to the UI through emit.
func (f *Flow) startPollLocked(timeoutKey string, check pollCheck) {
	f.stopPollLocked()
	f.mu.Lock()
	ctx, cancel := context.WithTimeout(f.ctx, pollTimeout)
	f.cancelPoll = cancel
	gen := f.gen
	f.mu.Unlock()
	interval := pollInterval
	f.polls.Add(1)
	go func() {
		defer f.polls.Done()
		defer cancel()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		failures := 0
		for {
			select {
			case <-ctx.Done():
				if errors.Is(ctx.Err(), context.DeadlineExceeded) && f.current(gen) {
					f.emit(Step{Kind: StepError, Message: i18n.T(timeoutKey)})
				}
				return
			case <-ticker.C:
			}
			apply, checkErr := check(ctx)
			if ctx.Err() != nil {
				continue // stopped or timed out during the request
			}
			var transient *transientPollError
			if errors.As(checkErr, &transient) {
				if failures++; failures < maxPollFailures {
					continue // poll again at the next tick
				}
				checkErr = transient.err
			} else {
				failures = 0
			}
			if checkErr == nil && apply == nil {
				continue
			}
			st, err := f.step(func() (Step, error) {
				if !f.current(gen) {
					return Step{}, errStalePoll
				}
				if checkErr != nil {
					return Step{}, checkErr
				}
				return apply()
			})
			switch {
			case errors.Is(err, errStalePoll):
			case err != nil:
				f.emit(Step{Kind: StepError, Message: err.Error()})
			default:
				f.emit(st)
			}
			return
		}
	}()
}

// transientPollError is a failed poll that may succeed at the next tick
// (network or HTTP error, unreadable answer), as opposed to an answer of the
// identity service that ends the flow.
type transientPollError struct{ err error }

func (e *transientPollError) Error() string { return e.err.Error() }
func (e *transientPollError) Unwrap() error { return e.err }

// errStalePoll ends a poll whose challenge was answered, changed or canceled
// while its request was in flight.
var errStalePoll = errors.New("stale poll")

// startOOBPollLocked polls AdvanceAuthentication while an out-of-band
// challenge (push, e-mail link...) is pending.
func (f *Flow) startOOBPollLocked() {
	client, body := f.client, advanceBody(f.sessionID, "Poll", f.mech.MechanismID, "")
	f.startPollLocked("pam.timed_out_waiting_for", func(ctx context.Context) (func() (Step, error), error) {
		raw, err := request(ctx, client, advanceRoute, body)
		if err != nil {
			return nil, &transientPollError{err}
		}
		var resp advanceResponse
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, &transientPollError{err}
		}
		if resp.Success && resp.Result.Summary == "OobPending" {
			return nil, nil
		}
		return func() (Step, error) {
			f.collectPasswordHints(raw)
			return f.handleAdvanceLocked(&resp)
		}, nil
	})
}

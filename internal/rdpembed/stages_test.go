package rdpembed

import (
	"slices"
	"testing"
)

// The connection stages of a connecting session are reported once each, the
// stage reached goes with an end before connecting, never after it.
func TestConnectionStages(t *testing.T) {
	rec := &stateRecorder{}
	m := NewManager(rec.add)
	s := &Session{ID: "s1", state: StateConnecting, stage: StageGateway, viewers: map[*viewer]struct{}{}, onState: m.onState}
	s.setStage(StageGateway) // the initial stage: not reported again
	s.setStage(StageSession)
	s.setStage(StageSession)
	s.setState(StateClosed, "refused")
	s.setStage(StageGateway)
	want := []StateEvent{
		{ID: "s1", State: StateConnecting, Stage: StageSession},
		{ID: "s1", State: StateClosed, Message: "refused", Stage: StageSession},
	}
	if got := rec.list(); !slices.Equal(got, want) {
		t.Fatalf("events %+v, want %+v", got, want)
	}

	// Connected: no stage after it, nor with its end.
	rec = &stateRecorder{}
	m = NewManager(rec.add)
	s = &Session{ID: "s2", state: StateConnecting, stage: StageGateway, viewers: map[*viewer]struct{}{}, onState: m.onState}
	s.setState(StateConnected, "")
	s.setStage(StageSession)
	s.setState(StateClosed, "")
	want = []StateEvent{{ID: "s2", State: StateConnected}, {ID: "s2", State: StateClosed}}
	if got := rec.list(); !slices.Equal(got, want) {
		t.Fatalf("events %+v, want %+v", got, want)
	}

	// Ended before any stage was read: the gateway failed.
	rec = &stateRecorder{}
	m = NewManager(rec.add)
	s = &Session{ID: "s3", state: StateConnecting, viewers: map[*viewer]struct{}{}, onState: m.onState}
	s.setState(StateClosed, "unreachable")
	if got := rec.list(); len(got) != 1 || got[0].Stage != StageGateway {
		t.Fatalf("events %+v", got)
	}
}

package core_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/core"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/models"
	"github.com/xhd2015/dot-pkgs/go-pkgs/net/streaming/types"
)

type diffCodec struct {
	fail bool
}

func (c *diffCodec) Diff(prev, next []byte) ([]byte, error) {
	if c.fail {
		return nil, errors.New("boom")
	}
	var pn, nn struct{ N int }
	_ = json.Unmarshal(prev, &pn)
	_ = json.Unmarshal(next, &nn)
	return json.Marshal(map[string]any{"from": pn.N, "to": nn.N})
}

func doc(n int) []byte {
	b, _ := json.Marshal(map[string]any{"n": n, "text": fmt.Sprintf("doc-%d", n)})
	return b
}

func fixedClock(start time.Time) (func() time.Time, func(time.Duration)) {
	now := start
	return func() time.Time { return now }, func(d time.Duration) { now = now.Add(d) }
}

func subscribe(t *testing.T, hub *core.Hub, ch types.ChannelName, cursor *models.Cursor) (*core.Subscriber, []models.Plan) {
	t.Helper()
	sub, plans, err := hub.Subscribe([]models.Subscription{{Name: string(ch), Channel: ch, Cursor: cursor}})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	return sub, plans
}

func TestSnapshotThenPatchChainAndCursorResolution(t *testing.T) {
	now, advance := fixedClock(time.Unix(1000, 0))
	hub := core.NewHub(core.Options{Now: now, NewStreamID: func() types.StreamID { return "s1" }})
	ch := hub.CreateChannel("c", &diffCodec{})

	sub0, plans0 := subscribe(t, hub, "c", nil)
	if len(plans0[0].Frames) != 0 {
		t.Fatalf("before first publish plan = %d frames, want 0", len(plans0[0].Frames))
	}
	rev, err := ch.Publish(doc(1))
	if err != nil || rev != 1 {
		t.Fatalf("first publish: rev=%d err=%v", rev, err)
	}
	frames := sub0.Take()
	if len(frames) != 1 || frames[0].Kind != types.KindSnapshot || frames[0].Rev != 1 || frames[0].Reason != types.ReasonInitial {
		t.Fatalf("first live = %+v", frames)
	}
	sub0.Close()

	for n := 2; n <= 4; n++ {
		rev, err = ch.Publish(doc(n))
		if err != nil || rev != uint64(n) {
			t.Fatalf("publish %d: rev=%d err=%v", n, rev, err)
		}
	}

	tests := []struct {
		name   string
		cursor *models.Cursor
		want   types.Kind
		reason types.Reason
		count  int
		base   uint64
	}{
		{"no cursor", nil, types.KindSnapshot, types.ReasonInitial, 1, 0},
		{"epoch mismatch", &models.Cursor{StreamID: "old", Rev: 2}, types.KindSnapshot, types.ReasonEpoch, 1, 0},
		{"ahead", &models.Cursor{StreamID: "s1", Rev: 9}, types.KindSnapshot, types.ReasonAhead, 1, 0},
		{"at head", &models.Cursor{StreamID: "s1", Rev: 4}, types.KindSync, "", 1, 0},
		{"backfill", &models.Cursor{StreamID: "s1", Rev: 1}, types.KindPatch, "", 3, 1},
		{"too old rev", &models.Cursor{StreamID: "s1", Rev: 0}, types.KindSnapshot, types.ReasonStale, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sub, plans := subscribe(t, hub, "c", tt.cursor)
			defer sub.Close()
			frames := plans[0].Frames
			if len(frames) != tt.count {
				t.Fatalf("frames = %d, want %d: %+v", len(frames), tt.count, frames)
			}
			if frames[0].Kind != tt.want || frames[0].Reason != tt.reason {
				t.Fatalf("first = kind %q reason %q, want %q/%q", frames[0].Kind, frames[0].Reason, tt.want, tt.reason)
			}
			if tt.base != 0 && frames[0].Base != tt.base {
				t.Fatalf("first base = %d, want %d", frames[0].Base, tt.base)
			}
			for i := 1; i < len(frames); i++ {
				if frames[i].Kind != types.KindPatch || frames[i].Base != frames[i-1].Rev || frames[i].Rev != frames[i-1].Rev+1 {
					t.Fatalf("broken backfill at %d: %+v", i, frames)
				}
			}
		})
	}

	advance(3 * time.Minute)
	if sub, plans := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: 1}); len(plans[0].Frames) != 3 {
		t.Fatalf("within lookback frames = %d", len(plans[0].Frames))
	} else {
		sub.Close()
	}
	advance(3 * time.Minute)
	sub, plans := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: 1})
	defer sub.Close()
	if len(plans[0].Frames) != 1 || plans[0].Frames[0].Kind != types.KindSnapshot || plans[0].Frames[0].Reason != types.ReasonStale {
		t.Fatalf("expired cursor = %+v", plans[0].Frames)
	}
}

func TestLookbackByteLimitAndReset(t *testing.T) {
	now, _ := fixedClock(time.Unix(1000, 0))
	hub := core.NewHub(core.Options{Now: now, MaxLookbackBytes: 80, NewStreamID: func() types.StreamID { return "s1" }})
	ch := hub.CreateChannel("c", &diffCodec{})
	_, _ = ch.Publish(doc(1))
	_, _ = ch.Publish(doc(2))
	_, _ = ch.Publish(doc(3))
	sub, plans := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: 1})
	defer sub.Close()
	if len(plans[0].Frames) != 1 || plans[0].Frames[0].Kind != types.KindSnapshot {
		t.Fatalf("byte-trimmed cursor = %+v", plans[0].Frames)
	}

	sub2, _ := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: 3})
	defer sub2.Close()
	ch.PublishReset(doc(4))
	sub3, plans3 := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: 2})
	defer sub3.Close()
	if len(plans3[0].Frames) != 1 || plans3[0].Frames[0].Kind != types.KindSnapshot || plans3[0].Frames[0].Reason != types.ReasonStale {
		t.Fatalf("after reset = %+v", plans3[0].Frames)
	}
}

func TestCodecFailureFallsBackToSnapshot(t *testing.T) {
	now, _ := fixedClock(time.Unix(1000, 0))
	hub := core.NewHub(core.Options{Now: now, NewStreamID: func() types.StreamID { return "s1" }})
	codec := &diffCodec{}
	ch := hub.CreateChannel("c", codec)
	_, _ = ch.Publish(doc(1))
	sub, _ := subscribe(t, hub, "c", nil)
	defer sub.Close()
	_ = sub.Take()
	codec.fail = true
	rev, _ := ch.Publish(doc(2))
	if rev != 2 {
		t.Fatalf("rev = %d", rev)
	}
	live := sub.Take()
	if len(live) != 1 || live[0].Kind != types.KindSnapshot || live[0].Reason != types.ReasonFallback {
		t.Fatalf("live fallback = %+v", live)
	}
	old, plans := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: 1})
	defer old.Close()
	if len(plans[0].Frames) != 1 || plans[0].Frames[0].Kind != types.KindSnapshot || plans[0].Frames[0].Reason != types.ReasonStale {
		t.Fatalf("old cursor = %+v", plans[0].Frames)
	}
}

func TestSubscriberOverflowGetsSnapshotNotGap(t *testing.T) {
	now, _ := fixedClock(time.Unix(1000, 0))
	hub := core.NewHub(core.Options{
		Now:              now,
		MaxPendingFrames: 2,
		MaxPendingBytes:  1 << 20,
		NewStreamID:      func() types.StreamID { return "s1" },
	})
	ch := hub.CreateChannel("c", &diffCodec{})
	_, _ = ch.Publish(doc(1))
	sub, _ := subscribe(t, hub, "c", nil)
	defer sub.Close()
	// Publish without taking: queue overflows to a snapshot.
	for n := 2; n <= 5; n++ {
		_, _ = ch.Publish(doc(n))
	}
	frames := sub.Take()
	if len(frames) == 0 {
		t.Fatal("no frames")
	}
	if frames[len(frames)-1].Kind != types.KindSnapshot && frames[0].Kind != types.KindSnapshot {
		t.Fatalf("overflow queue did not contain a snapshot: %+v", frames)
	}
	// Any sequence must be contiguous per channel: snapshot then base+1 patches.
	rev := uint64(0)
	for i, f := range frames {
		switch f.Kind {
		case types.KindSnapshot:
			rev = f.Rev
		case types.KindPatch:
			if f.Base != rev || f.Rev != rev+1 {
				t.Fatalf("gap at %d: base=%d rev=%d last=%d", i, f.Base, f.Rev, rev)
			}
			rev = f.Rev
		}
	}
}

func TestOnFirstLastAndMultiChannel(t *testing.T) {
	now, _ := fixedClock(time.Unix(1000, 0))
	hub := core.NewHub(core.Options{Now: now, NewStreamID: func() types.StreamID { return "s1" }})
	a := hub.CreateChannel("a", nil)
	b := hub.CreateChannel("b", nil)
	var first, last int
	hub.OnFirst("a", func() { first++ })
	hub.OnLast("a", func() { last++ })

	sub, plans, err := hub.Subscribe([]models.Subscription{{Name: "a", Channel: "a"}, {Name: "b", Channel: "b"}})
	if err != nil || len(plans) != 2 || first != 1 {
		t.Fatalf("subscribe: err=%v plans=%d first=%d", err, len(plans), first)
	}
	a.Publish(doc(1))
	b.Publish(doc(2))
	got := sub.Take()
	if len(got) != 2 {
		t.Fatalf("multi-channel frames = %d", len(got))
	}
	sub.Close()
	if last != 1 || hub.Count("a") != 0 {
		t.Fatalf("after close: last=%d count=%d", last, hub.Count("a"))
	}
}

func TestConcurrentPublishAndSubscribe(t *testing.T) {
	now, _ := fixedClock(time.Unix(1000, 0))
	hub := core.NewHub(core.Options{Now: now, NewStreamID: func() types.StreamID { return "s1" }})
	ch := hub.CreateChannel("c", &diffCodec{})
	_, _ = ch.Publish(doc(0))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 1; i <= 50; i++ {
			_, _ = ch.Publish(doc(i))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			sub, plans := subscribe(t, hub, "c", &models.Cursor{StreamID: "s1", Rev: uint64(i)})
			sub.Close()
			_ = plans
		}
	}()
	wg.Wait()
}

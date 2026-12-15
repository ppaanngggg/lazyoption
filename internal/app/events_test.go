package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"lazyoption/internal/engine"
	"lazyoption/internal/replay"
	"lazyoption/internal/settings"
	"lazyoption/internal/store"
)

func TestEventBus_PublishSubscribeAndNonBlocking(t *testing.T) {
	bus := NewEventBus()
	ch, unsub := bus.Subscribe(1)
	defer unsub()

	// Publish 2 events into a buffer-1 channel; second must not block.
	bus.Publish(Event{Topic: TopicStrategies, Action: "created", ResourceID: 1, Summary: "first"})
	bus.Publish(Event{Topic: TopicStrategies, Action: "updated", ResourceID: 1, Summary: "second"})

	select {
	case evt := <-ch:
		if evt.Topic != TopicStrategies || evt.Action != "created" || evt.ResourceID != 1 || evt.Timestamp == "" {
			t.Fatalf("unexpected event: %+v", evt)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}

	unsub()
	if _, open := <-ch; open {
		t.Fatal("expected channel closed after unsubscribe")
	}
}

func TestEventBus_CloseTerminatesSubscribersAndIsIdempotent(t *testing.T) {
	bus := NewEventBus()
	ch1, unsub1 := bus.Subscribe(1)
	ch2, unsub2 := bus.Subscribe(1)

	bus.Close()
	// Repeated Close and unsub after Close must not panic.
	bus.Close()
	unsub1()
	unsub2()

	if _, open := <-ch1; open {
		t.Fatal("expected ch1 closed after EventBus.Close")
	}
	if _, open := <-ch2; open {
		t.Fatal("expected ch2 closed after EventBus.Close")
	}

	// Publish after Close is a safe no-op.
	bus.Publish(Event{Topic: TopicStrategies, Action: "updated", ResourceID: 1})

	// Subscribe after Close returns an already-closed channel.
	ch3, unsub3 := bus.Subscribe(1)
	defer unsub3()
	if _, open := <-ch3; open {
		t.Fatal("expected subscription after Close to return closed channel")
	}
}

func TestService_StrategyMutationsPublishEvents(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	cfgMgr, err := settings.NewManager(st)
	if err != nil {
		t.Fatalf("settings.NewManager: %v", err)
	}

	svc := New(st, cfgMgr)
	ch, unsub := svc.SubscribeEvents()
	defer unsub()

	icSpec, err := engine.BuildPreset("iron_condor", engine.PresetOptions{
		Symbols:   []string{"SPY"},
		MinDTE:    0,
		MaxDTE:    0,
		MinDelta:  0.08,
		MaxDelta:  0.14,
		WingWidth: 5,
	})
	if err != nil {
		t.Fatalf("BuildPreset: %v", err)
	}
	created, err := svc.CreateStrategy(store.StrategyRecord{
		Name:      "SPY 0DTE IC",
		Structure: "iron_condor",
		Spec:      icSpec,
	})
	if err != nil {
		t.Fatalf("CreateStrategy: %v", err)
	}

	select {
	case evt := <-ch:
		if evt.Topic != TopicStrategies || evt.Action != "created" || evt.ResourceID != created.ID {
			t.Fatalf("unexpected create event: %+v", evt)
		}
	case <-time.After(time.Second):
		t.Fatal("expected strategies created event")
	}

	if err := svc.DeleteStrategy(created.ID); err != nil {
		t.Fatalf("DeleteStrategy: %v", err)
	}

	select {
	case evt := <-ch:
		if evt.Topic != TopicStrategies || evt.Action != "deleted" || evt.ResourceID != created.ID {
			t.Fatalf("unexpected delete event: %+v", evt)
		}
	case <-time.After(time.Second):
		t.Fatal("expected strategies deleted event")
	}
}

func TestEventBus_ProgressEventCarriesDataPayload(t *testing.T) {
	bus := NewEventBus()
	ch, unsub := bus.Subscribe(4)
	defer unsub()

	prog := replay.Progress{
		CompletedDays: 120,
		TotalDays:     479,
		CurrentDate:   "2025-06-25",
		ProgressPct:   25.05,
	}
	bus.Publish(Event{
		Topic:      TopicExperiments,
		Action:     "progress",
		ResourceID: 42,
		Data:       prog,
	})
	bus.Publish(Event{
		Topic:      TopicExperiments,
		Action:     "completed",
		ResourceID: 42,
	})

	evt := <-ch
	raw, err := json.Marshal(evt)
	if err != nil {
		t.Fatalf("json.Marshal progress event: %v", err)
	}
	var decoded struct {
		Topic      string          `json:"topic"`
		Action     string          `json:"action"`
		ResourceID int64           `json:"resource_id"`
		Data       replay.Progress `json:"data"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal progress event: %v", err)
	}
	if decoded.Topic != TopicExperiments || decoded.Action != "progress" || decoded.ResourceID != 42 {
		t.Fatalf("unexpected header: %+v", decoded)
	}
	if decoded.Data != prog {
		t.Fatalf("data = %+v, want %+v", decoded.Data, prog)
	}

	evt2 := <-ch
	raw2, err := json.Marshal(evt2)
	if err != nil {
		t.Fatalf("json.Marshal completed event: %v", err)
	}
	if strings.Contains(string(raw2), `"data"`) {
		t.Fatalf("expected nil Data to be omitted from JSON, got %s", string(raw2))
	}
}

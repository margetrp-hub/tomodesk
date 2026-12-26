package eventbus

import "testing"

func TestBrokerFanOutAndUnsubscribe(t *testing.T) {
	b := NewBroker[string]()
	ch1, unsub1 := b.Subscribe(4)
	ch2, unsub2 := b.Subscribe(4)
	defer unsub2()

	b.Publish("task_done")
	if got := <-ch1; got != "task_done" {
		t.Fatalf("ch1 got %q", got)
	}
	if got := <-ch2; got != "task_done" {
		t.Fatalf("ch2 got %q", got)
	}
	unsub1()
	b.Publish("after_unsub")
	if got := <-ch2; got != "after_unsub" {
		t.Fatalf("ch2 got %q", got)
	}
}

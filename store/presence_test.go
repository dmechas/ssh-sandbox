package store

import (
	"reflect"
	"testing"
	"time"
)

func recv(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatalf("no notification: %s", what)
	}
}

func drain(ch <-chan struct{}) {
	for {
		select {
		case <-ch:
		default:
			return
		}
	}
}

func TestJoinNotifiesOthers(t *testing.T) {
	s, _ := newStore(t)
	a, leaveA := s.Join("ana")
	defer leaveA()
	drain(a)
	b, leaveB := s.Join("bob")
	defer leaveB()
	recv(t, a, "A should hear B join")
	drain(b)
	if _, err := s.AddIdea("bob", "Idea"); err != nil {
		t.Fatal(err)
	}
	recv(t, a, "A should hear new idea")
	recv(t, b, "B should hear new idea")
}

func TestOnlineDedupesSameUser(t *testing.T) {
	s, _ := newStore(t)
	s.SetName("ana", "Ana")
	_, leave1 := s.Join("ana")
	_, leave2 := s.Join("ana")
	if got := s.Online(); !reflect.DeepEqual(got, []string{"Ana"}) {
		t.Fatalf("Online = %v, want [Ana]", got)
	}
	leave1()
	if got := s.Online(); !reflect.DeepEqual(got, []string{"Ana"}) {
		t.Fatalf("after one leave Online = %v, want [Ana]", got)
	}
	leave2()
	if got := s.Online(); len(got) != 0 {
		t.Fatalf("after both leave Online = %v, want empty", got)
	}
}

func TestOnlineSortedWithUnnamed(t *testing.T) {
	s, _ := newStore(t)
	s.SetName("z", "Zoe")
	s.SetName("a", "Ana")
	_, l1 := s.Join("z")
	_, l2 := s.Join("a")
	_, l3 := s.Join("new")
	defer l1()
	defer l2()
	defer l3()
	if got := s.Online(); !reflect.DeepEqual(got, []string{"(new)", "Ana", "Zoe"}) {
		t.Fatalf("Online = %v", got)
	}
}

func TestLeaveIdempotent(t *testing.T) {
	s, _ := newStore(t)
	_, leave1 := s.Join("ana")
	_, leave2 := s.Join("ana")
	leave1()
	leave1()
	if got := len(s.Online()); got != 1 {
		t.Fatalf("double leave removed other session: Online len = %d", got)
	}
	leave2()
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	s, _ := newStore(t)
	_, leave := s.Join("ana") // never read
	defer leave()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			s.AddIdea("bob", "x")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("AddIdea blocked on slow subscriber")
	}
}

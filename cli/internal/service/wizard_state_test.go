package service

import "testing"

func TestStateCloneIsIndependent(t *testing.T) {
	s := NewState()
	s.Set("a", "1")
	c := s.Clone()
	c.Set("a", "2")
	c.Set("b", true)
	if s.String("a") != "1" || s.Has("b") {
		t.Errorf("changing the clone changed the original: a=%q has b=%v", s.String("a"), s.Has("b"))
	}
}

func TestStateWithoutDropsOnlyThatKey(t *testing.T) {
	s := NewState()
	s.Set("a", "1")
	s.Set("b", "2")
	w := s.Without("a")
	if w.Has("a") || w.String("b") != "2" {
		t.Errorf("Without(a) = has a %v, b %q", w.Has("a"), w.String("b"))
	}
	if !s.Has("a") {
		t.Error("Without changed the original")
	}
}

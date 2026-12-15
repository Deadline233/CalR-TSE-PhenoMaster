package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func expectPageAlive(t *testing.T, done <-chan struct{}, delay time.Duration) {
	t.Helper()
	select {
	case <-done:
		t.Fatal("application exited while a page was open / refreshing")
	case <-time.After(delay):
	}
}
func expectPageExit(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("application stayed alive after final page disconnected")
	}
}
func TestPageLifetimeWaitsForLastTabAndNeverStartsWithoutPage(t *testing.T) {
	done := make(chan struct{})
	p := newPageLifetime(20*time.Millisecond, func() { close(done) })
	expectPageAlive(t, done, 40*time.Millisecond)
	one, ok := p.attach()
	if !ok {
		t.Fatal("first page refused")
	}
	two, ok := p.attach()
	if !ok {
		t.Fatal("second page refused")
	}
	one()
	one()
	expectPageAlive(t, done, 40*time.Millisecond)
	two()
	expectPageExit(t, done)
	if _, ok := p.attach(); ok {
		t.Fatal("a committed exit was revived")
	}
}
func TestPageRefreshAndReconnectCancelPendingExit(t *testing.T) {
	done := make(chan struct{})
	p := newPageLifetime(25*time.Millisecond, func() { close(done) })
	for i := 0; i < 20; i++ {
		leave, ok := p.attach()
		if !ok {
			t.Fatal("refresh refused")
		}
		leave()
	}
	leave, ok := p.attach()
	if !ok {
		t.Fatal("final replacement page refused")
	}
	expectPageAlive(t, done, 70*time.Millisecond)
	leave()
	expectPageExit(t, done)
}
func TestPageLifetimeConcurrentDisconnects(t *testing.T) {
	done := make(chan struct{})
	p := newPageLifetime(20*time.Millisecond, func() { close(done) })
	var leaves []func()
	for i := 0; i < 32; i++ {
		leave, _ := p.attach()
		leaves = append(leaves, leave)
	}
	var wg sync.WaitGroup
	for _, leave := range leaves {
		wg.Add(1)
		go func(f func()) { defer wg.Done(); f(); f() }(leave)
	}
	wg.Wait()
	expectPageExit(t, done)
}
func TestPageConnectionHTTPDetectsClosedStreamsAndGuardsOrigin(t *testing.T) {
	done := make(chan struct{})
	a := &app{token: "test", pages: newPageLifetime(25*time.Millisecond, func() { close(done) })}
	s := httptest.NewServer(http.HandlerFunc(a.handler))
	defer s.Close()
	a.host = strings.TrimPrefix(s.URL, "http://")
	url := s.URL + "/test/api/page-connection"
	invalid, _ := http.NewRequest("GET", url, nil)
	invalid.Header.Set("Origin", "http://example.invalid")
	bad, e := s.Client().Do(invalid)
	if e != nil {
		t.Fatal(e)
	}
	bad.Body.Close()
	if bad.StatusCode != 403 {
		t.Fatal(bad.StatusCode)
	}
	expectPageAlive(t, done, 40*time.Millisecond)
	connect := func() *http.Response {
		t.Helper()
		res, e := s.Client().Get(url)
		if e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
			res.Body.Close()
			t.Fatal(res.StatusCode, res.Header)
		}
		reader := bufio.NewReader(res.Body)
		line, e := reader.ReadString('\n')
		if e != nil || line != "retry: 1000\n" {
			res.Body.Close()
			t.Fatal(line, e)
		}
		return res
	}
	first, second := connect(), connect()
	first.Body.Close()
	expectPageAlive(t, done, 60*time.Millisecond)
	second.Body.Close()
	expectPageExit(t, done)
}

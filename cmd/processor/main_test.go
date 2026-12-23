package main

import "testing"

func TestSettings(t *testing.T) {
	for _, tt := range []struct {
		cfg settings
		ok  bool
	}{
		{settings{workers: 4, batch: 500, prefetch: 1000}, true},
		{settings{workers: 1, batch: 500, prefetch: 500}, true},
		{settings{workers: 1, batch: 500, prefetch: 499}, false},
		{settings{workers: 1, batch: 500, prefetch: 2001}, false},
		{settings{workers: 0, batch: 500, prefetch: 1000}, false},
	} {
		if err := tt.cfg.check(); (err == nil) != tt.ok {
			t.Errorf("%+v: %v", tt.cfg, err)
		}
	}
}

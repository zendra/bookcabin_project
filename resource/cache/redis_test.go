package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/zendra/bookcabin_project/config"
)

func newTestRedis(t *testing.T) (*Redis, *miniredis.Miniredis) {
	t.Helper()
	srv := miniredis.RunT(t)
	r := NewRedis(config.RedisConfig{Addr: srv.Addr(), Protocol: 2, TimeoutMs: 100})
	t.Cleanup(func() { r.Close() })
	return r, srv
}

func TestRedis_SetGet(t *testing.T) {
	r, _ := newTestRedis(t)
	ctx := context.Background()

	if err := r.Set(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatal(err)
	}
	val, found, err := r.Get(ctx, "k")
	if err != nil || !found || string(val) != "v" {
		t.Errorf("Get = %q, %v, %v", val, found, err)
	}
}

func TestRedis_MissingKeyIsNotAnError(t *testing.T) {
	r, _ := newTestRedis(t)
	val, found, err := r.Get(context.Background(), "nope")
	if err != nil || found || val != nil {
		t.Errorf("Get = %q, %v, %v; want a plain miss", val, found, err)
	}
}

func TestRedis_Expires(t *testing.T) {
	r, srv := newTestRedis(t)
	ctx := context.Background()
	_ = r.Set(ctx, "k", []byte("v"), time.Minute)

	srv.FastForward(time.Minute + time.Second)
	if _, found, _ := r.Get(ctx, "k"); found {
		t.Error("entry must expire after its TTL")
	}
}

func TestRedis_DownReturnsErrorFast(t *testing.T) {
	r, srv := newTestRedis(t)
	srv.Close()

	start := time.Now()
	_, _, err := r.Get(context.Background(), "k")
	if err == nil {
		t.Fatal("want an error when Redis is down")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("took %s; a down Redis must fail within the configured timeout", elapsed)
	}
	if err := r.Ping(context.Background()); err == nil {
		t.Error("Ping must fail when Redis is down")
	}
}

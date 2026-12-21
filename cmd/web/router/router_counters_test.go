package router

import (
	"context"
	"net/http"
	"testing"

	"github.com/abnormal-bytes/demo-go-app/cmd/web/handlers/counters"
	"github.com/abnormal-bytes/demo-go-app/internal/models"
)

type oneCounter struct{}

func (oneCounter) Get(_ context.Context, name string) (models.Counter, error) {
	return models.Counter{Name: name, Value: 7}, nil
}

func (oneCounter) IncrementExisting(_ context.Context, name string) (models.Counter, error) {
	return models.Counter{Name: name, Value: 8}, nil
}

func TestCounterRoutesAreMountedOnlyWithADatabase(t *testing.T) {
	if rr := get(AppMux(testDeps()), "/api/reference/counters/homepage"); rr.Code != http.StatusNotFound {
		t.Fatalf("without postgres = %d; want 404", rr.Code)
	}

	d := testDeps(func(d *Deps) { d.Counters = counters.New(counters.Options{Counters: oneCounter{}}) })
	if rr := get(AppMux(d), "/api/reference/counters/homepage"); rr.Code != http.StatusOK {
		t.Fatalf("with postgres = %d; want 200", rr.Code)
	}
}

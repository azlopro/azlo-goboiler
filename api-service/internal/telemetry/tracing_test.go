package telemetry

import (
	"context"
	"testing"
)

func TestInitTracerProvider(t *testing.T) {
	tp, err := InitTracerProvider("localhost:4318")
	if err != nil {
		t.Fatal(err)
	}
	_ = tp.Shutdown(context.Background())
}

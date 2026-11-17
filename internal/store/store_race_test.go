package store

import (
	"fmt"
	"sync"
	"testing"

	commonv1pb "go.opentelemetry.io/proto/otlp/common/v1"
	colsv1pb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcev1pb "go.opentelemetry.io/proto/otlp/resource/v1"
)

// Concurrent OTLP exports from several services must not race on the resource map
// (run with -race), and every service must be recorded.
func TestStoreConcurrentAppendLogs(t *testing.T) {
	s, err := New(1000, 1000, 1000)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range 8 {
		service := fmt.Sprintf("service-%d", i%3)
		wg.Go(func() {
			for range 50 {
				s.AppendLogs([]*colsv1pb.ResourceLogs{{
					Resource: &resourcev1pb.Resource{Attributes: []*commonv1pb.KeyValue{{
						Key:   "service.name",
						Value: &commonv1pb.AnyValue{Value: &commonv1pb.AnyValue_StringValue{StringValue: service}},
					}}},
				}})
			}
		})
	}
	wg.Wait()

	if got := len(s.Services()); got != 3 {
		t.Errorf("Services() returned %d services, want 3", got)
	}
}

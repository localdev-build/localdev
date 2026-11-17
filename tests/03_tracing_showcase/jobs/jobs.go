// Package jobs is the order-processing queue between orders and worker: a Redis list of JSON
// messages that carry the trace context, so the worker's spans continue the order's trace.
package jobs

import (
	"context"
	"encoding/json"
	"time"

	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// Queue is the Redis list holding the jobs.
const Queue = "jobs:process-order"

// Job asks the worker to process an order.
type Job struct {
	OrderID  int64 `json:"orderId"`
	Product  int   `json:"product"`
	Quantity int   `json:"quantity"`
	// TraceContext carries the W3C trace context (traceparent, tracestate) of the enqueuer.
	TraceContext map[string]string `json:"traceContext"`
	EnqueuedAt   time.Time         `json:"enqueuedAt"`
}

// Push adds job to the queue, with the trace context of ctx.
func Push(ctx context.Context, client *redis.Client, job Job) error {
	job.TraceContext = map[string]string{}
	otel.GetTextMapPropagator().Inject(ctx, propagation.MapCarrier(job.TraceContext))
	job.EnqueuedAt = time.Now()
	message, err := json.Marshal(job)
	if err != nil {
		return err
	}
	return client.RPush(ctx, Queue, message).Err()
}

// Pop waits up to timeout for a job. The returned context carries the enqueuer's trace context;
// ok is false when no job arrived in time.
func Pop(ctx context.Context, client *redis.Client, timeout time.Duration) (jobCtx context.Context, job Job, ok bool, err error) {
	result, err := client.BLPop(ctx, timeout, Queue).Result()
	if err == redis.Nil {
		return ctx, Job{}, false, nil
	}
	if err != nil {
		return ctx, Job{}, false, err
	}
	if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
		return ctx, Job{}, false, err
	}
	return otel.GetTextMapPropagator().Extract(ctx, propagation.MapCarrier(job.TraceContext)), job, true, nil
}

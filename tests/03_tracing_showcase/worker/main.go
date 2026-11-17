// worker processes the queued orders: each job continues the trace of the request that queued
// it. It also runs a long reconciliation job that fails at the end, to show what a long-running
// failure looks like:
//
//   - RECONCILE_DURATION (default 90s; try 20m): how long the job runs. Its span is exported
//     only when it ends, so until then the trace shows only its finished batches, as "root missing".
//   - RECONCILE_EVERY (default 5m): how often it runs. The first run starts after 30 s.
//   - WORKER_CRASH_DURING_RECONCILE=true: the worker exits halfway through. The job's span never
//     ends, so it is never exported: the trace stays "root missing", and ldev shows the worker as
//     crashed.
package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/03_tracing_showcase/common"
	"github.com/localdev-build/localdev/tests/03_tracing_showcase/jobs"
)

var tracer = otel.Tracer("worker")

func main() {
	common.Main(func(ctx context.Context) error {
		db, err := common.Postgres(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		queue, err := common.Redis(ctx)
		if err != nil {
			return err
		}
		defer queue.Close()

		go reconcileLoop(ctx, db)
		return consume(ctx, db, queue)
	})
}

func consume(ctx context.Context, db *pgxpool.Pool, queue *redis.Client) error {
	for ctx.Err() == nil {
		jobCtx, job, ok, err := jobs.Pop(ctx, queue, 2*time.Second)
		if err != nil {
			if ctx.Err() == nil {
				log.Error().Err(err).Msg("could not read the queue")
				time.Sleep(time.Second)
			}
			continue
		}
		if ok {
			process(jobCtx, db, job)
		}
	}
	return ctx.Err()
}

// process handles one order; jobCtx carries the trace of the request that queued it.
func process(jobCtx context.Context, db *pgxpool.Pool, job jobs.Job) {
	ctx, span := tracer.Start(jobCtx, "process "+jobs.Queue,
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(
			attribute.String("messaging.system", "redis"),
			attribute.String("messaging.destination.name", jobs.Queue),
			attribute.Int64("app.order_id", job.OrderID),
			attribute.Int64("app.queue_wait_ms", time.Since(job.EnqueuedAt).Milliseconds()),
		))
	defer span.End()

	status := "completed"
	if err := step(ctx, "charge payment", 50, 400, 0.1, "card declined"); err != nil {
		status = "payment_failed"
		span.SetStatus(codes.Error, "payment failed: "+err.Error())
		log.Error().Ctx(ctx).Err(err).Msgf("order %d: payment failed", job.OrderID)
	} else {
		step(ctx, "send confirmation email", 20, 120, 0, "")
	}
	if _, err := db.Exec(ctx, `UPDATE orders SET status = $2 WHERE id = $1`, job.OrderID, status); err != nil {
		span.RecordError(err)
	}
	log.Info().Ctx(ctx).Msgf("order %d %s", job.OrderID, status)
}

// step is a span that takes minMs–maxMs and fails with the given probability.
func step(ctx context.Context, name string, minMs, maxMs int, failRate float64, failure string) error {
	_, span := tracer.Start(ctx, name)
	defer span.End()
	time.Sleep(time.Duration(minMs+rand.IntN(maxMs-minMs)) * time.Millisecond)
	if rand.Float64() < failRate {
		err := errors.New(failure)
		span.RecordError(err)
		span.SetStatus(codes.Error, failure)
		return err
	}
	return nil
}

func reconcileLoop(ctx context.Context, db *pgxpool.Pool) {
	every := common.Duration("RECONCILE_EVERY", 5*time.Minute)
	duration := common.Duration("RECONCILE_DURATION", 90*time.Second)
	crash := os.Getenv("WORKER_CRASH_DURING_RECONCILE") == "true"

	wait := 30 * time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		reconcile(ctx, db, duration, crash)
		wait = every
	}
}

// reconcile is the long job: a span per 10 s batch, and the job's own span, which is exported
// only when the job ends and fails if any order's payment failed.
func reconcile(ctx context.Context, db *pgxpool.Pool, duration time.Duration, crash bool) {
	ctx, span := tracer.Start(ctx, "reconcile orders", trace.WithNewRoot(),
		trace.WithAttributes(attribute.String("app.planned_duration", duration.String())))
	defer span.End()
	log.Info().Ctx(ctx).Msgf("reconciliation started, will take %s", duration)

	batches := max(1, int(duration/(10*time.Second)))
	for batch := 1; batch <= batches; batch++ {
		batchCtx, batchSpan := tracer.Start(ctx, fmt.Sprintf("reconcile batch %d/%d", batch, batches))
		var pending int
		db.QueryRow(batchCtx, `SELECT count(*) FROM orders WHERE status = 'pending'`).Scan(&pending)
		batchSpan.SetAttributes(attribute.Int("app.pending_orders", pending))
		select {
		case <-ctx.Done():
			batchSpan.End()
			span.SetStatus(codes.Error, "interrupted: the worker is shutting down")
			return
		case <-time.After(duration / time.Duration(batches)):
		}
		batchSpan.End()

		if crash && batch == batches/2+1 {
			// Simulates the process dying mid-job (a crash, an OOM kill, kill -9): deferred
			// span.End() calls don't run, so the job's span is never exported.
			log.Error().Ctx(ctx).Msg("worker crashing in the middle of the reconciliation")
			os.Exit(3)
		}
	}

	var failed int
	db.QueryRow(ctx, `SELECT count(*) FROM orders WHERE status = 'payment_failed'`).Scan(&failed)
	if failed > 0 {
		err := fmt.Errorf("%d orders have no payment", failed)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		log.Error().Ctx(ctx).Err(err).Msg("reconciliation failed")
		return
	}
	log.Info().Ctx(ctx).Msg("reconciliation finished")
}

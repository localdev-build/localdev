// orders stores orders in Postgres and queues each one for the worker. The queued job carries the
// trace context, so the worker's processing shows up in the same trace, after the request ended.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/03_tracing_showcase/common"
	"github.com/localdev-build/localdev/tests/03_tracing_showcase/jobs"
)

var tracer = otel.Tracer("orders")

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

		if _, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS orders (
			id bigserial PRIMARY KEY,
			product int NOT NULL,
			quantity int NOT NULL,
			status text NOT NULL DEFAULT 'pending',
			created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}

		mux := http.NewServeMux()
		mux.HandleFunc("POST /orders", func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			product, _ := strconv.Atoi(r.URL.Query().Get("product"))
			quantity, _ := strconv.Atoi(r.URL.Query().Get("quantity"))

			var id int64
			if err := db.QueryRow(ctx, `INSERT INTO orders (product, quantity) VALUES ($1, $2) RETURNING id`,
				product, quantity).Scan(&id); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			trace.SpanFromContext(ctx).SetAttributes(attribute.Int64("app.order_id", id))

			// A producer span: the hand-over to the queue, which the worker's consumer span follows.
			pubCtx, span := tracer.Start(ctx, "publish "+jobs.Queue, trace.WithSpanKind(trace.SpanKindProducer),
				trace.WithAttributes(attribute.String("messaging.system", "redis"), attribute.String("messaging.destination.name", jobs.Queue)))
			err := jobs.Push(pubCtx, queue, jobs.Job{OrderID: id, Product: product, Quantity: quantity})
			if err != nil {
				span.RecordError(err)
				span.SetStatus(codes.Error, err.Error())
			}
			span.End()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			log.Info().Ctx(ctx).Msgf("order %d created and queued", id)
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"id":%d}`, id)
		})
		return common.Serve(ctx, mux)
	})
}

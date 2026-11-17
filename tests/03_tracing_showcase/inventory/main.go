// inventory keeps the stock of 20 products in Postgres. Some reads are slow, and reservations
// fail with 409 when a product runs out; a background restock refills it.
package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/03_tracing_showcase/common"
)

var tracer = otel.Tracer("inventory")

func main() {
	common.Main(func(ctx context.Context) error {
		db, err := common.Postgres(ctx)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := setup(ctx, db); err != nil {
			return err
		}
		go restock(ctx, db)

		mux := http.NewServeMux()
		mux.HandleFunc("GET /stock/{product}", func(w http.ResponseWriter, r *http.Request) { getStock(w, r, db) })
		mux.HandleFunc("POST /reserve", func(w http.ResponseWriter, r *http.Request) { reserve(w, r, db) })
		return common.Serve(ctx, mux)
	})
}

func setup(ctx context.Context, db *pgxpool.Pool) error {
	if _, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS stock (product int PRIMARY KEY, quantity int NOT NULL)`); err != nil {
		return err
	}
	for product := 1; product <= 20; product++ {
		if _, err := db.Exec(ctx, `INSERT INTO stock VALUES ($1, $2) ON CONFLICT DO NOTHING`, product, 5+rand.IntN(20)); err != nil {
			return err
		}
	}
	return nil
}

func getStock(w http.ResponseWriter, r *http.Request, db *pgxpool.Pool) {
	ctx := r.Context()
	product := r.PathValue("product")
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("app.product", product))

	if rand.IntN(10) == 0 {
		// About one read in ten hits a slow query, so the waterfall has something to find.
		log.Warn().Ctx(ctx).Msgf("slow stock lookup for product %s", product)
		db.Exec(ctx, `SELECT pg_sleep(0.3)`)
	}
	var quantity int
	err := db.QueryRow(ctx, `SELECT quantity FROM stock WHERE product = $1`, product).Scan(&quantity)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "unknown product", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, `{"product":%s,"quantity":%d}`, product, quantity)
}

func reserve(w http.ResponseWriter, r *http.Request, db *pgxpool.Pool) {
	ctx := r.Context()
	product, _ := strconv.Atoi(r.URL.Query().Get("product"))
	quantity, _ := strconv.Atoi(r.URL.Query().Get("quantity"))
	trace.SpanFromContext(ctx).SetAttributes(attribute.Int("app.product", product), attribute.Int("app.quantity", quantity))

	var left int
	err := db.QueryRow(ctx,
		`UPDATE stock SET quantity = quantity - $2 WHERE product = $1 AND quantity >= $2 RETURNING quantity`,
		product, quantity).Scan(&left)
	if errors.Is(err, pgx.ErrNoRows) {
		// A 4xx isn't a server error: the server span stays unset, the caller decides.
		log.Info().Ctx(ctx).Msgf("product %d is out of stock", product)
		http.Error(w, "out of stock", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	fmt.Fprintf(w, `{"left":%d}`, left)
}

// restock tops up products that are running low, every 30 s.
func restock(ctx context.Context, db *pgxpool.Pool) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		spanCtx, span := tracer.Start(ctx, "restock")
		tag, err := db.Exec(spanCtx, `UPDATE stock SET quantity = quantity + 20 WHERE quantity < 5`)
		if err == nil {
			span.SetAttributes(attribute.Int64("app.restocked_products", tag.RowsAffected()))
		}
		span.End()
	}
}

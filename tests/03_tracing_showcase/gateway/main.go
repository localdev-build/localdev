// gateway is the entry point: product pages are cached in Redis for 15 s (so traces show both
// hits and misses), and a checkout reserves stock and creates the order in parallel.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/03_tracing_showcase/common"
)

var (
	client       = common.HTTPClient()
	inventoryURL = common.Env("INVENTORY_URL", "http://localhost:10102")
	ordersURL    = common.Env("ORDERS_URL", "http://localhost:10103")
)

func main() {
	common.Main(func(ctx context.Context) error {
		cache, err := common.Redis(ctx)
		if err != nil {
			return err
		}
		defer cache.Close()

		mux := http.NewServeMux()
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
		mux.HandleFunc("GET /products/{id}", func(w http.ResponseWriter, r *http.Request) { product(w, r, cache) })
		mux.HandleFunc("POST /checkout", checkout)
		return common.Serve(ctx, mux)
	})
}

func product(w http.ResponseWriter, r *http.Request, cache *redis.Client) {
	ctx := r.Context()
	id := r.PathValue("id")
	span := trace.SpanFromContext(ctx)
	key := "product:" + id

	if cached, err := cache.Get(ctx, key).Result(); err == nil {
		span.SetAttributes(attribute.Bool("app.cache_hit", true))
		w.Write([]byte(cached))
		return
	}
	span.SetAttributes(attribute.Bool("app.cache_hit", false))

	status, body, err := call(ctx, http.MethodGet, inventoryURL+"/stock/"+id)
	if err != nil || status != http.StatusOK {
		fail(w, ctx, status, body, err)
		return
	}
	cache.Set(ctx, key, body, 15*time.Second)
	w.Write(body)
}

func checkout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	product, quantity := query.Get("product"), query.Get("quantity")
	params := fmt.Sprintf("?product=%s&quantity=%s", product, quantity)

	// Both calls run at once: the waterfall shows them side by side.
	var wg sync.WaitGroup
	var reserveStatus, orderStatus int
	var reserveBody, orderBody []byte
	var reserveErr, orderErr error
	wg.Go(func() {
		reserveStatus, reserveBody, reserveErr = call(ctx, http.MethodPost, inventoryURL+"/reserve"+params)
	})
	wg.Go(func() { orderStatus, orderBody, orderErr = call(ctx, http.MethodPost, ordersURL+"/orders"+params) })
	wg.Wait()

	switch {
	case reserveErr != nil || reserveStatus >= 500:
		fail(w, ctx, reserveStatus, reserveBody, reserveErr)
	case orderErr != nil || orderStatus >= 500:
		fail(w, ctx, orderStatus, orderBody, orderErr)
	case reserveStatus == http.StatusConflict:
		log.Warn().Ctx(ctx).Msgf("checkout of product %s refused: out of stock", product)
		http.Error(w, "out of stock", http.StatusConflict)
	default:
		w.WriteHeader(http.StatusCreated)
		w.Write(orderBody)
	}
}

func call(ctx context.Context, method, url string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

// fail answers 502 and marks the server span as failed, with the reason.
func fail(w http.ResponseWriter, ctx context.Context, status int, body []byte, err error) {
	if err == nil {
		err = fmt.Errorf("upstream answered %d: %s", status, body)
	}
	span := trace.SpanFromContext(ctx)
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
	log.Error().Ctx(ctx).Err(err).Msg("request failed")
	if errors.Is(err, context.Canceled) {
		return
	}
	http.Error(w, err.Error(), http.StatusBadGateway)
}

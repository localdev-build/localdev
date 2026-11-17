// loadgen plays users: every LOAD_INTERVAL (default 2s) a session browses 1–3 products and,
// four times in ten, checks out. Each session is one trace, from the session span down to the
// database queries and the worker's processing of the order.
package main

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/localdev-build/localdev/tests/03_tracing_showcase/common"
)

var (
	tracer     = otel.Tracer("loadgen")
	client     = common.HTTPClient()
	gatewayURL = common.Env("GATEWAY_URL", "http://localhost:10101")
)

func main() {
	common.Main(func(ctx context.Context) error {
		waitForGateway(ctx)
		interval := common.Duration("LOAD_INTERVAL", 2*time.Second)
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(interval):
			}
			session(ctx)
		}
	})
}

func waitForGateway(ctx context.Context) {
	for ctx.Err() == nil {
		if resp, err := http.Get(gatewayURL + "/healthz"); err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func session(ctx context.Context) {
	ctx, span := tracer.Start(ctx, "user session", trace.WithNewRoot())
	defer span.End()

	browsed := 1 + rand.IntN(3)
	var product int
	for range browsed {
		product = 1 + rand.IntN(20)
		request(ctx, http.MethodGet, fmt.Sprintf("/products/%d", product))
		time.Sleep(time.Duration(50+rand.IntN(200)) * time.Millisecond) // the user reads the page
	}
	span.SetAttributes(attribute.Int("app.products_viewed", browsed))

	if rand.IntN(10) < 4 {
		status := request(ctx, http.MethodPost, fmt.Sprintf("/checkout?product=%d&quantity=%d", product, 1+rand.IntN(3)))
		span.SetAttributes(attribute.Bool("app.checked_out", status == http.StatusCreated))
		if status >= 500 {
			span.SetStatus(codes.Error, fmt.Sprintf("checkout failed with %d", status))
		}
	}
}

func request(ctx context.Context, method, path string) int {
	req, _ := http.NewRequestWithContext(ctx, method, gatewayURL+path, nil)
	resp, err := client.Do(req)
	if err != nil {
		log.Error().Ctx(ctx).Err(err).Msgf("%s %s failed", method, path)
		return 0
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

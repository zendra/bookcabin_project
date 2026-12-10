// Command bookcabin_project runs the flight search service.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // zone data inside the binary, so WIB/WITA/WIT load on any machine

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/handler"
	"github.com/zendra/bookcabin_project/middleware"
	"github.com/zendra/bookcabin_project/resource/cache"
	httpclient "github.com/zendra/bookcabin_project/resource/http"
	"github.com/zendra/bookcabin_project/service/aggregator"
	"github.com/zendra/bookcabin_project/service/provider"
	"github.com/zendra/bookcabin_project/service/search"
)

func main() {
	if err := run(); err != nil {
		slog.Error("service stopped with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "config/config.yaml", "path to the YAML config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err // e.g. missing file, bad YAML, or an unknown key
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)) // level info by default
	slog.SetDefault(logger)
	logger.Info("config loaded",
		"path", *configPath,
		"cache_enabled", cfg.Cache.Enabled(),
		"providers", enabledProviders(cfg),
	)

	h, cleanup := buildHandler(cfg, logger)
	defer cleanup()

	srv := &http.Server{
		Addr:         cfg.Server.Addr,
		Handler:      h,
		ReadTimeout:  cfg.Server.ReadTimeout(),
		WriteTimeout: cfg.Server.WriteTimeout(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout())
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("http server shutdown: %w", err)
	}
	logger.Info("http server stopped")
	return nil
}

// buildHandler wires providers, cache, search service, handler and middleware.
func buildHandler(cfg *config.Config, logger *slog.Logger) (h http.Handler, cleanup func()) {
	cleanup = func() {}

	agg := aggregator.New(cfg.Search.GlobalTimeout(), logger, buildSources(cfg, logger)...)
	if cfg.Cache.Enabled() {
		redis := cache.NewRedis(cfg.Cache.Redis)
		cleanup = func() { _ = redis.Close() }
		pingRedis(redis, logger)
		agg.WithCache(redis, cfg.Cache.TTL())
	}
	weights := search.RankingWeights{
		Price:    cfg.Search.RankingWeights.Price,
		Duration: cfg.Search.RankingWeights.Duration,
		Stops:    cfg.Search.RankingWeights.Stops,
	}
	searchService := search.New(agg, weights, logger)

	mux := http.NewServeMux()
	handler.New(searchService, logger).Register(mux)

	// RequestID runs first so the others can use the ID.
	return middleware.Chain(mux, middleware.RequestID, middleware.AccessLog(logger), middleware.Recover(logger)), cleanup
}

// buildSources creates the client and adapter of every enabled provider.
func buildSources(cfg *config.Config, log *slog.Logger) []aggregator.Source {
	var sources []aggregator.Source
	for _, p := range cfg.Providers.All() {
		if !p.Config.Enabled {
			continue
		}
		var fp aggregator.FlightProvider
		switch p.Name {
		case config.ProviderGarudaIndonesia:
			fp = provider.NewGarudaAdapter(httpclient.NewGarudaClient(p.Config), log)
		case config.ProviderLionAir:
			fp = provider.NewLionAdapter(httpclient.NewLionClient(p.Config), log)
		case config.ProviderBatikAir:
			fp = provider.NewBatikAdapter(httpclient.NewBatikClient(p.Config), log)
		case config.ProviderAirAsia:
			fp = provider.NewAirAsiaAdapter(httpclient.NewAirAsiaClient(p.Config), log)
		default:
			continue // config.Providers.All() only lists the four above
		}
		sources = append(sources, aggregator.Source{Provider: fp, Timeout: p.Config.Timeout()})
	}
	return sources
}

// pingRedis logs whether Redis is reachable. The service runs without it.
func pingRedis(r *cache.Redis, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := r.Ping(ctx); err != nil {
		log.Warn("redis not reachable; searches will call the providers until it is", "error", err)
		return
	}
	log.Info("redis connected")
}

func enabledProviders(cfg *config.Config) []string {
	var names []string
	for _, p := range cfg.Providers.All() {
		if p.Config.Enabled {
			names = append(names, p.Name)
		}
	}
	return names
}

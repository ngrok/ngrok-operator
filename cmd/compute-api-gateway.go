package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-logr/logr"
	"github.com/ngrok/ngrok-operator/internal/computeapi"
	"github.com/ngrok/ngrok-operator/internal/flags"
	"github.com/spf13/cobra"
	ctrl "sigs.k8s.io/controller-runtime"
)

func init() {
	rootCmd.AddCommand(computeAPIGatewayCmd())
}

func computeAPIGatewayCmd() *cobra.Command {
	var healthListen, upstream, tokenFile, caFile string
	var endpointFile, accessKeyHashFile string
	var serverAddr, rootCAs string
	cmd := &cobra.Command{
		Use: "compute-api-gateway",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			gateway, err := computeapi.NewGateway(upstream, tokenFile, accessKeyHashFile, caFile)
			if err != nil {
				return err
			}

			var ready atomic.Bool
			healthMux := http.NewServeMux()
			healthMux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
			healthMux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
				if !ready.Load() {
					http.Error(w, "ngrok endpoint is not ready", http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
			})
			healthServer := &http.Server{Addr: healthListen, Handler: healthMux, ReadHeaderTimeout: 10 * time.Second}
			healthErr := make(chan error, 1)
			go func() {
				if err := healthServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
					healthErr <- fmt.Errorf("serve compute API gateway health checks: %w", err)
				}
			}()

			listener, err := computeapi.Listen(ctx, computeapi.EndpointConfig{
				URLFile: endpointFile, Authtoken: os.Getenv("NGROK_ACCESS_TOKEN"),
				ConnectURL: serverAddr, RootCAs: rootCAs,
				Logger: slog.New(logr.ToSlogHandler(ctrl.Log.WithName("compute-api").WithName("agent"))),
			})
			if err != nil {
				_ = healthServer.Shutdown(context.Background())
				return err
			}
			defer func() {
				if err := listener.Agent().Disconnect(); err != nil {
					ctrl.Log.Error(err, "disconnect Compute gateway")
				}
			}()
			ready.Store(true)

			server := &http.Server{Handler: gateway, ReadHeaderTimeout: 10 * time.Second}
			proxyErr := make(chan error, 1)
			go func() {
				if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
					proxyErr <- fmt.Errorf("serve Compute Kubernetes API over ngrok: %w", err)
				}
			}()

			select {
			case <-ctx.Done():
				ready.Store(false)
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = server.Shutdown(shutdownCtx)
				_ = listener.CloseWithContext(shutdownCtx)
				_ = healthServer.Shutdown(shutdownCtx)
				return nil
			case err := <-healthErr:
				return err
			case err := <-proxyErr:
				ready.Store(false)
				return err
			}
		},
	}
	cmd.Flags().StringVar(&healthListen, "health-listen", ":8081", "Address on which health probes listen")
	cmd.Flags().StringVar(&upstream, "kubernetes-api", "https://kubernetes.default.svc", "Kubernetes API URL")
	cmd.Flags().StringVar(&tokenFile, "token-file", "/var/run/secrets/kubernetes.io/serviceaccount/token", "Projected ServiceAccount token")
	cmd.Flags().StringVar(&caFile, "ca-file", "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt", "Kubernetes CA bundle")
	cmd.Flags().StringVar(&endpointFile, "endpoint-file", "/etc/ngrok/compute-api/endpoint", "Internal ngrok endpoint URL file")
	cmd.Flags().StringVar(&accessKeyHashFile, "access-key-hash-file", "/etc/ngrok/compute-api/access-key-sha256", "SHA-256 verifier for the Compute access key")
	flags.ServerAddr(cmd.Flags(), &serverAddr)
	flags.RootCAs(cmd.Flags(), &rootCAs)
	return cmd
}

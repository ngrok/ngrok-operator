/*
Copyright 2022.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package cmd

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.

	// typically only use blank imports in main
	// but we treat each of these cmd's as their own
	// "main", they are all subcommands
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"github.com/spf13/cobra"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	ingressv1alpha1 "github.com/ngrok/ngrok-operator/api/ingress/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	ngrokv1alpha1 "github.com/ngrok/ngrok-operator/api/ngrok/v1alpha1"
	agentcontroller "github.com/ngrok/ngrok-operator/internal/controller/agent"
	"github.com/ngrok/ngrok-operator/internal/controller/labels"
	"github.com/ngrok/ngrok-operator/internal/drain"
	"github.com/ngrok/ngrok-operator/internal/flags"
	"github.com/ngrok/ngrok-operator/internal/healthcheck"
	"github.com/ngrok/ngrok-operator/internal/version"
	"github.com/ngrok/ngrok-operator/pkg/agent"
	// +kubebuilder:scaffold:imports
)

func init() {
	rootCmd.AddCommand(agentCmd())

	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(gatewayv1.Install(scheme))
	utilruntime.Must(ingressv1alpha1.AddToScheme(scheme))
	utilruntime.Must(ngrokv1alpha1.AddToScheme(scheme))
	utilruntime.Must(ngrokv1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

type agentManagerOpts struct {
	flags.ManagerOptions

	// flags
	serverAddr      string
	watchNamespace  string
	log             *flags.LogOptions
	watchNamespaces []string

	// feature flags
	enableFeatureIngress          bool
	enableFeatureGateway          bool
	disableGatewayReferenceGrants bool

	// agent(tunnel driver) flags
	region  string
	rootCAs string

	defaultDomainReclaimPolicy string

	// env vars
	namespace string
}

func agentCmd() *cobra.Command {
	var opts agentManagerOpts
	c := &cobra.Command{
		Use: "agent-manager",
		RunE: func(c *cobra.Command, _ []string) error {
			return runAgentController(c.Context(), opts)
		},
	}

	fs := c.Flags()
	flags.Manager(fs, &opts.ManagerOptions, "agent-manager")
	flags.IngressWatchNamespace(fs, &opts.watchNamespace)
	c.Flags().StringArrayVar(&opts.watchNamespaces, "watch-namespace", nil, "Namespace to watch for AgentEndpoint resources. May be repeated to watch several namespaces. Defaults to, and an empty value means, all namespaces.")

	// agent(tunnel driver) flags
	flags.Region(fs, &opts.region)
	flags.ServerAddr(fs, &opts.serverAddr)
	flags.RootCAs(fs, &opts.rootCAs)

	// feature flags
	flags.IngressEnabled(fs, &opts.enableFeatureIngress)
	flags.GatewayEnabled(fs, &opts.enableFeatureGateway)
	flags.GatewayDisableReferenceGrants(fs, &opts.disableGatewayReferenceGrants)
	flags.DefaultDomainReclaimPolicy(fs, &opts.defaultDomainReclaimPolicy)

	opts.log = flags.Log(fs)

	return c
}

// watchNamespaceCacheConfig turns the repeatable --watch-namespace flag into a
// cache scope. Callers may pass the flag more than once to watch the union of
// several namespaces — the Helm chart does this to watch both a user-specified
// ingress namespace and the dedicated Compute replica namespace. An empty value
// means "all namespaces", so it widens the scope rather than narrowing it: a
// nil return tells the caller to leave DefaultNamespaces unset.
func watchNamespaceCacheConfig(watchNamespaces []string) map[string]cache.Config {
	if len(watchNamespaces) == 0 {
		return nil
	}
	watched := make(map[string]cache.Config, len(watchNamespaces))
	for _, ns := range watchNamespaces {
		if ns == "" {
			return nil
		}
		watched[ns] = cache.Config{}
	}
	return watched
}

func runAgentController(_ context.Context, opts agentManagerOpts) error {
	logger, err := opts.log.Logger()
	if err != nil {
		return err
	}
	ctrl.SetLogger(logger)
	warnUnknownEnv()

	defaultDomainReclaimPolicy, err := validateDomainReclaimPolicy(opts.defaultDomainReclaimPolicy)
	if err != nil {
		return err
	}

	buildInfo := version.Get()
	setupLog.Info("starting agent-manager", "version", buildInfo.Version, "commit", buildInfo.GitCommit)

	var ok bool
	opts.namespace, ok = os.LookupEnv("POD_NAMESPACE")
	if !ok {
		return errors.New("POD_NAMESPACE environment variable should be set, but was not")
	}

	options := ctrl.Options{
		Scheme: scheme,
		Metrics: server.Options{
			BindAddress: opts.MetricsAddr,
		},
		WebhookServer:          webhook.NewServer(webhook.Options{Port: 9443}),
		HealthProbeBindAddress: opts.ProbeAddr,
		LeaderElection:         false,

		// The KubernetesOperator CR is a singleton owned by the operator and always
		// lives in the release namespace, regardless of `watchNamespace`. Pin its
		// cache scope to the release namespace so the drain state checker can always
		// read it, and so RBAC for it can stay narrowly scoped to the release namespace.
		Cache: cache.Options{
			ByObject: map[client.Object]cache.ByObject{
				&ngrokv1.KubernetesOperator{}: {
					Namespaces: map[string]cache.Config{
						opts.namespace: {},
					},
				},
			},
		},
	}
	if opts.enableFeatureIngress && opts.watchNamespace != "" {
		opts.watchNamespaces = append(opts.watchNamespaces, opts.watchNamespace)
	}
	if watched := watchNamespaceCacheConfig(opts.watchNamespaces); watched != nil {
		setupLog.Info("watching namespaces", "namespaces", slices.Sorted(maps.Keys(watched)))
		options.Cache.DefaultNamespaces = watched
	} else {
		setupLog.Info("watching all namespaces")
	}

	// create default config and clientset for use outside the mgr.Start() blocking loop
	k8sConfig := ctrl.GetConfigOrDie()
	// Log each API warning once. Every write to a deprecated kind returns the
	// same deprecation warning.
	k8sConfig.WarningHandlerWithContext = ctrllog.NewKubeAPIWarningLogger(ctrllog.KubeAPIWarningLoggerOptions{Deduplicate: true})
	mgr, err := ctrl.NewManager(k8sConfig, options)
	if err != nil {
		return fmt.Errorf("unable to start agent-manager: %w", err)
	}

	// shared features between Ingress and Gateway (tunnels)
	agentComments := []string{}
	if opts.enableFeatureGateway {
		agentComments = append(agentComments, `{"gateway": "gateway-api"}`)
	}

	rootCAs := "trusted"
	if opts.rootCAs != "" {
		rootCAs = opts.rootCAs
	}

	ad, err := agent.NewDriver(
		agent.WithAgentConnectURL(opts.serverAddr),
		agent.WithAgentConnectCAs(rootCAs),
		agent.WithLogger(ctrl.Log.WithName("drivers").WithName("agent")),
		agent.WithAgentComments(agentComments...),
	)

	if err != nil {
		return fmt.Errorf("unable to create agent driver: %w", err)
	}

	// register healthcheck for tunnel driver
	healthcheck.RegisterHealthChecker(ad)

	// Create drain state checker - controller will use this to check if draining
	drainState := drain.NewStateChecker(mgr.GetClient(), opts.namespace, opts.ReleaseName)

	if err = (&agentcontroller.AgentEndpointReconciler{
		Client:                     mgr.GetClient(),
		Log:                        ctrl.Log.WithName("controllers").WithName("agentendpoint"),
		Scheme:                     mgr.GetScheme(),
		Recorder:                   mgr.GetEventRecorder("agentendpoint-controller"),
		AgentDriver:                ad,
		DefaultDomainReclaimPolicy: defaultDomainReclaimPolicy,
		ControllerLabels:           labels.NewControllerLabelValues(opts.namespace, opts.ManagerName),
		DrainState:                 drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "AgentEndpoint")
		os.Exit(1)
	}

	// register healthchecks
	if err := mgr.AddReadyzCheck("readyz", func(req *http.Request) error {
		return healthcheck.Ready(req.Context(), req)
	}); err != nil {
		return fmt.Errorf("error setting up readyz check: %w", err)
	}
	if err := mgr.AddHealthzCheck("healthz", func(req *http.Request) error {
		return healthcheck.Alive(req.Context(), req)
	}); err != nil {
		return fmt.Errorf("error setting up health check: %w", err)
	}

	setupLog.Info("starting agent-manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		return fmt.Errorf("error starting agent-manager: %w", err)
	}

	return nil
}

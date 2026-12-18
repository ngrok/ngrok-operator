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
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	// Import all Kubernetes client auth plugins (e.g. Azure, GCP, OIDC, etc.)
	// to ensure that exec-entrypoint and run can make use of them.

	"k8s.io/client-go/discovery"
	// typically only use blank imports in main
	// but we treat each of these cmd's as their own
	// "main", they are all subcommands
	_ "k8s.io/client-go/plugin/pkg/client/auth"
	"k8s.io/client-go/rest"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	ctrllog "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
	gatewayv1beta1 "sigs.k8s.io/gateway-api/apis/v1beta1"

	"github.com/ngrok/ngrok-api-go/v9"

	ingressv1alpha1 "github.com/ngrok/ngrok-operator/api/ingress/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	ngrokv1alpha1 "github.com/ngrok/ngrok-operator/api/ngrok/v1alpha1"
	"github.com/ngrok/ngrok-operator/internal/controller"
	computecontroller "github.com/ngrok/ngrok-operator/internal/controller/compute"
	gatewaycontroller "github.com/ngrok/ngrok-operator/internal/controller/gateway"
	ingresscontroller "github.com/ngrok/ngrok-operator/internal/controller/ingress"
	"github.com/ngrok/ngrok-operator/internal/controller/labels"
	ngrokcontroller "github.com/ngrok/ngrok-operator/internal/controller/ngrok"
	privateendpointscontroller "github.com/ngrok/ngrok-operator/internal/controller/privateendpoints"
	servicecontroller "github.com/ngrok/ngrok-operator/internal/controller/service"
	"github.com/ngrok/ngrok-operator/internal/drain"
	"github.com/ngrok/ngrok-operator/internal/flags"
	"github.com/ngrok/ngrok-operator/internal/legacy"
	"github.com/ngrok/ngrok-operator/internal/ngrokapi"
	pe "github.com/ngrok/ngrok-operator/internal/privateendpoints"
	"github.com/ngrok/ngrok-operator/internal/version"
	"github.com/ngrok/ngrok-operator/pkg/managerdriver"
	gatewayv1alpha2 "sigs.k8s.io/gateway-api/apis/v1alpha2"
	// +kubebuilder:scaffold:imports
)

func init() {
	rootCmd.AddCommand(apiCmd())

	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(gatewayv1.Install(scheme))
	utilruntime.Must(gatewayv1beta1.Install(scheme))
	utilruntime.Must(gatewayv1alpha2.Install(scheme))
	utilruntime.Must(ingressv1alpha1.AddToScheme(scheme))
	utilruntime.Must(ngrokv1alpha1.AddToScheme(scheme))
	utilruntime.Must(ngrokv1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

type apiManagerOpts struct {
	flags.ManagerOptions

	// flags
	electionID              string
	serverAddr              string
	apiURL                  string
	ingressControllerName   string
	ingressWatchNamespace   string
	ngrokMetadata           map[string]string
	description             string
	log                     *flags.LogOptions
	clusterDomain           string
	computeBaseURL          string
	computeRemoteAccess     bool
	computeGatewayName      string
	computeReplicaNamespace string
	computeMetadata         string

	// when true, ngrok-op will allow required fields to be optional
	// then it will go Ready and log errors about registration state due to missing required fields
	// this is useful for marketplace installations where our users do not have a chance to add their required configuration
	// yet we still want a 1-click install to work
	//
	// when false, ngrok-op will require all required fields to be present before going Ready
	// and will log errors about missing required fields
	oneClickDemoMode bool

	// feature flags
	enableFeatureIngress          bool
	enableFeatureGateway          bool
	enableFeaturePrivateEndpoints bool
	disableGatewayReferenceGrants bool

	// env vars
	namespace string

	region string

	defaultDomainReclaimPolicy string
	drainPolicy                ngrokv1.DrainPolicy
}

func apiCmd() *cobra.Command {
	var opts apiManagerOpts
	c := &cobra.Command{
		Use: "api-manager",
		RunE: func(c *cobra.Command, _ []string) error {
			return startOperator(c.Context(), opts)
		},
	}

	fs := c.Flags()
	flags.Manager(fs, &opts.ManagerOptions, "ngrok-ingress-controller-manager")
	fs.StringVar(&opts.electionID, "election-id", "", "The name of the Lease that holds the leader lock. Leader election is off when empty; the chart sets it")
	flags.Metadata(fs, &opts.ngrokMetadata)
	flags.Description(fs, &opts.description)
	flags.Region(fs, &opts.region)
	flags.ServerAddr(fs, &opts.serverAddr)
	flags.APIURL(fs, &opts.apiURL)
	flags.ClusterDomain(fs, &opts.clusterDomain)
	flags.IngressControllerName(fs, &opts.ingressControllerName)
	flags.IngressWatchNamespace(fs, &opts.ingressWatchNamespace)
	fs.StringVar(&opts.computeMetadata, "compute-metadata", "", "JSON compute metadata block to include in the KubernetesOperator API resource metadata")
	fs.StringVar(&opts.computeBaseURL, "compute-base-url", "", "The base URL of the compute service")
	fs.BoolVar(&opts.computeRemoteAccess, "compute-remote-access", false, "Provision remote Kubernetes API access for Compute")
	fs.StringVar(&opts.computeGatewayName, "compute-gateway-name", "ngrok-operator-gateway", "Deployment serving the Compute Kubernetes API endpoint")
	fs.StringVar(&opts.computeReplicaNamespace, "compute-replica-namespace", "ngrok-compute", "Namespace where Compute manages replicas")

	// feature flags
	flags.OneClickDemoMode(fs, &opts.oneClickDemoMode)
	flags.IngressEnabled(fs, &opts.enableFeatureIngress)
	flags.GatewayEnabled(fs, &opts.enableFeatureGateway)
	flags.GatewayDisableReferenceGrants(fs, &opts.disableGatewayReferenceGrants)
	flags.PrivateEndpointsEnabled(fs, &opts.enableFeaturePrivateEndpoints)
	flags.DefaultDomainReclaimPolicy(fs, &opts.defaultDomainReclaimPolicy)
	flags.DrainPolicy(fs, (*string)(&opts.drainPolicy))

	opts.log = flags.Log(fs)

	return c
}

// startOperator starts the ngrok-op
func startOperator(ctx context.Context, opts apiManagerOpts) error {
	logger, err := opts.log.Logger()
	if err != nil {
		return err
	}
	ctrl.SetLogger(logger)
	warnUnknownEnv()

	buildInfo := version.Get()
	setupLog.Info("starting api-manager", "version", buildInfo.Version, "commit", buildInfo.GitCommit)

	// create default kubernetes config and clientset
	k8sConfig := ctrl.GetConfigOrDie()
	// Log each API warning once. Every write to a deprecated kind, such as the
	// legacy finalizer sweeper's patches, returns the same deprecation warning.
	k8sConfig.WarningHandlerWithContext = ctrllog.NewKubeAPIWarningLogger(ctrllog.KubeAPIWarningLoggerOptions{Deduplicate: true})
	k8sClient, err := client.New(k8sConfig, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("unable to create k8s client: %w", err)
	}

	tlsRouteCRDInstalled := false
	tcpRouteCRDInstalled := false
	// Unless we are fully opting-out of GWAPI support, check if the CRDs are installed. If not, disable GWAPI support
	if opts.enableFeatureGateway {
		discoveryClient, err := discovery.NewDiscoveryClientForConfig(k8sConfig)
		if err != nil {
			return fmt.Errorf("unable to create discovery client: %w", err)
		}

		apiGroupList, err := discoveryClient.ServerGroups()
		if err != nil {
			return fmt.Errorf("unable to list server groups: %w", err)
		}

		gatewayAPIGroupInstalled := false
		for _, group := range apiGroupList.Groups {
			if group.Name == "gateway.networking.k8s.io" {
				gatewayAPIGroupInstalled = true
				break
			}
		}
		if !gatewayAPIGroupInstalled {
			setupLog.Info("Gateway API CRDs not detected, Gateway feature set will be disabled")
			opts.enableFeatureGateway = false
		} else {
			// Check for optional TLSRoute/TCPRoute CRDs. They are in the experimental channel but not the standard channel, so depending on
			// which set of the Gateway API CRDs the user installed, we may or may not need to enable support for them.
			resourceList, err := discoveryClient.ServerResourcesForGroupVersion("gateway.networking.k8s.io/v1alpha2")
			if err != nil {
				setupLog.Error(err, "unable to check if TLSRoute/TCPRoute CRDs are installed, support for them will not be enabled")
			} else {
				for _, r := range resourceList.APIResources {
					if strings.EqualFold(r.Name, "TLSRoutes") {
						tlsRouteCRDInstalled = true
						continue
					}
					if strings.EqualFold(r.Name, "TCPRoutes") {
						tcpRouteCRDInstalled = true
						continue
					}
					// If we found both, no need to check other resources
					if tcpRouteCRDInstalled && tlsRouteCRDInstalled {
						break
					}
				}
			}

			if tcpRouteCRDInstalled {
				setupLog.Info("TCPRoute CRD detected, enabling TCPRoute support")
			} else {
				setupLog.Info("TCPRoute CRD not detected, disabling TCPRoute support. If you would like to use TCPRoute, make sure they are installed using the experimental CRD channel when installing the Gateway API CRDs")
			}

			if tlsRouteCRDInstalled {
				setupLog.Info("TLSRoute CRD detected, enabling TLSRoute support")
			} else {
				setupLog.Info("TLSRoute CRD not detected, disabling TLSRoute support. If you would like to use TLSRoutes, make sure they are installed using the experimental CRD channel when installing the Gateway API CRDs")
			}

		}
	}

	var ok bool
	opts.namespace, ok = os.LookupEnv("POD_NAMESPACE")
	if !ok {
		return errors.New("POD_NAMESPACE environment variable should be set, but was not")
	}
	if opts.computeRemoteAccess && opts.computeReplicaNamespace == opts.namespace {
		return errors.New("compute replica namespace must differ from the operator namespace")
	}

	mgr, err := loadManager(k8sConfig, opts)
	if err != nil {
		return fmt.Errorf("unable to load manager: %w", err)
	}

	if opts.oneClickDemoMode {
		return runOneClickDemoMode(ctx, mgr)
	}

	return runNormalMode(ctx, opts, k8sClient, mgr, tcpRouteCRDInstalled, tlsRouteCRDInstalled)
}

// runOneClickDemoMode runs the operator in a one-click demo mode, meaning:
// - the operator will start even if required fields are missing
// - the operator will log errors about missing required fields
// - the operator will go Ready and log errors about registration state due to missing required fields
func runOneClickDemoMode(ctx context.Context, mgr ctrl.Manager) error {
	// register healthchecks
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		return fmt.Errorf("error setting up readyz check: %w", err)
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		return fmt.Errorf("error setting up health check: %w", err)
	}

	// start a ticker to print demo log messages
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		for {
			select {
			case <-ctx.Done():
				break
			case <-ticker.C:
				setupLog.Error(errors.New("Running in one-click-demo mode"), "Ready even if required fields are missing!")
				setupLog.Info("The ngrok-operator is running in one-click-demo mode which means the operator is not actually reconciling resources.")
				setupLog.Info("Please provide an ngrok access token in your Helm values to run the operator for real.")
				setupLog.Info("Please set `ngrok.features.oneClickDemoMode.enabled: false` in your Helm values to run the operator for real.")
			}
		}
	}()

	setupLog.Info("starting api-manager in one-click-demo mode")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		return fmt.Errorf("error starting api-manager: %w", err)
	}

	return nil
}

// runNormalMode runs the operator in normal operation mode
func runNormalMode(ctx context.Context, opts apiManagerOpts, k8sClient client.Client, mgr ctrl.Manager, tcpRouteCRDInstalled, tlsRouteCRDInstalled bool) error {
	// Warn if watchNamespace doesn't match the operator's installed namespace.
	// The operator should be installed in the same namespace it watches to ensure
	// the KubernetesOperator CR can be reconciled (the cache only watches the watchNamespace).
	if opts.ingressWatchNamespace != "" && opts.ingressWatchNamespace != opts.namespace {
		setupLog.Info("WARNING: watchNamespace does not match the operator's installed namespace. "+
			"The operator should be installed in the same namespace it watches. "+
			"KubernetesOperator reconciliation may not work correctly.",
			"watchNamespace", opts.ingressWatchNamespace,
			"operatorNamespace", opts.namespace)
	}

	defaultDomainReclaimPolicy, err := validateDomainReclaimPolicy(opts.defaultDomainReclaimPolicy)
	if err != nil {
		return err
	}

	ngrokClientset, ngrokClientConfig, err := loadNgrokClientset(ctx, opts)
	if err != nil {
		return fmt.Errorf("Unable to load ngrokClientSet: %w", err)
	}

	// Create drain orchestrator - handles the complete drain workflow.
	// - orchestrator.State() is passed to other controllers for read-only drain checking
	// - orchestrator is passed to KubernetesOperatorReconciler for executing drain
	drainOrchestrator := drain.NewOrchestrator(drain.OrchestratorConfig{
		Client:         mgr.GetClient(),
		Recorder:       mgr.GetEventRecorder("drain-orchestrator"),
		Log:            ctrl.Log.WithName("drain"),
		K8sOpNamespace: opts.namespace,
		K8sOpName:      opts.ReleaseName,
	})
	// drainState is the read-only interface passed to all other controllers
	drainState := drainOrchestrator.State()

	// register the k8sop in the ngrok API
	if err := createKubernetesOperator(ctx, k8sClient, opts); err != nil {
		return fmt.Errorf("unable to create KubernetesOperator: %w", err)
	}

	// k8sResourceDriver is the driver that will be used to interact with the k8s resources for all controllers
	// but primarily for kinds Ingress, Gateway, and ngrok CRDs
	var k8sResourceDriver *managerdriver.Driver
	if opts.enableFeatureIngress || opts.enableFeatureGateway {
		// we only need a driver if these features are enabled
		k8sResourceDriver, err = getK8sResourceDriver(ctx, mgr, opts, tcpRouteCRDInstalled, tlsRouteCRDInstalled, *defaultDomainReclaimPolicy, drainState)
		if err != nil {
			return fmt.Errorf("unable to create Driver: %w", err)
		}
	}

	if opts.enableFeatureIngress {
		setupLog.Info("Ingress feature set enabled")
		if err := enableIngressFeatureSet(ctx, opts, mgr, k8sResourceDriver, ngrokClientset, *defaultDomainReclaimPolicy, drainState); err != nil {
			return fmt.Errorf("unable to enable Ingress feature set: %w", err)
		}
	} else {
		setupLog.Info("Ingress feature set disabled")
	}

	if opts.enableFeatureGateway {
		setupLog.Info("Gateway feature set enabled")
		if err := enableGatewayFeatureSet(ctx, opts, mgr, k8sResourceDriver, ngrokClientset, tcpRouteCRDInstalled, tlsRouteCRDInstalled, drainState); err != nil {
			return fmt.Errorf("unable to enable Gateway feature set: %w", err)
		}

		if opts.disableGatewayReferenceGrants {
			setupLog.Info("Opting out of requiring ReferenceGrants in Gateway API config for cross namespace references")
		} else {
			setupLog.Info("ReferenceGrants will be required for cross namespace references in GatewayAPI Config")
		}
	} else {
		setupLog.Info("Gateway feature set disabled")
	}

	if opts.enableFeaturePrivateEndpoints {
		setupLog.Info("Private Endpoints feature set enabled")
		if err := enablePrivateEndpointsFeatureSet(opts, mgr, ngrokClientset); err != nil {
			return fmt.Errorf("unable to enable Private Endpoints feature set: %w", err)
		}
	}

	// new kubebuilder controllers will be generated here
	// please attach these to a feature set
	// +kubebuilder:scaffold:builder

	computeMode := resolveComputeMode(opts.computeMetadata, opts.computeRemoteAccess)
	if computeMode.legacyEnabledConfigured {
		setupLog.Info("compute.enabled is deprecated; use compute.poller.enabled")
	}
	if computeMode.remoteAccessOverridesPoller {
		setupLog.Info("remote access enabled; app-replica poller will not start")
	}

	// Runner protocol client for compute runners. It is shared by the
	// app-replica poller (register + status exchange), the remote-access
	// publisher (registration precedes access publication), and the
	// KubernetesOperator deletion path (decommission on permanent removal).
	var computeRunnerClient *computecontroller.RunnerClient
	computeMeta := computecontroller.ParseComputeMetadata(opts.computeMetadata)
	if computeMode.pollerEnabled || opts.computeRemoteAccess {
		reconcileMode := "poll"
		if opts.computeRemoteAccess {
			reconcileMode = "server"
		}
		computeRunnerClient = &computecontroller.RunnerClient{
			NgrokBaseClient: ngrok.NewBaseClient(ngrokClientConfig),
			ComputeBaseURL:  opts.computeBaseURL,
			JoinKey:         computeMeta.PoolJoinKey,
			ReconcileMode:   reconcileMode,
			Description:     computeMeta.Description,
			Metadata:        computeMeta.Metadata,
			Version:         version.GetVersion(),
		}
	}
	var decommissionComputeRunner func(context.Context, string) error
	if computeRunnerClient != nil {
		decommissionComputeRunner = computeRunnerClient.DecommissionByKubernetesOperatorID
	}

	// Always register the ngrok KubernetesOperator controller. It is independent of the feature set.
	if err := (&ngrokcontroller.KubernetesOperatorReconciler{
		Client:                    mgr.GetClient(),
		Log:                       ctrl.Log.WithName("controllers").WithName("KubernetesOperator"),
		Scheme:                    mgr.GetScheme(),
		Recorder:                  mgr.GetEventRecorder("kubernetes-operator-controller"),
		K8sOpNamespace:            opts.namespace,
		K8sOpName:                 opts.ReleaseName,
		NgrokClientset:            ngrokClientset,
		DrainOrchestrator:         drainOrchestrator,
		DecommissionComputeRunner: decommissionComputeRunner,
		ComputeMetadata:           json.RawMessage(opts.computeMetadata),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "KubernetesOperator")
		os.Exit(1)
	}

	// Compute uses the release namespace even when the manager cache only watches another namespace.
	if opts.computeRemoteAccess {
		if err := mgr.Add(&computecontroller.RemoteAccess{
			Client:           k8sClient,
			Log:              ctrl.Log.WithName("controllers").WithName("ComputeRemoteAccess"),
			Namespace:        opts.namespace,
			K8sOpName:        opts.ReleaseName,
			RunnerAPI:        computeRunnerClient,
			GatewayName:      opts.computeGatewayName,
			ReplicaNamespace: opts.computeReplicaNamespace,
			Interval:         10 * time.Second,
		}); err != nil {
			return fmt.Errorf("unable to add Compute remote access: %w", err)
		}
	}

	// App-replica poller: polls the runner status exchange and reconciles
	// Deployments. Only run it for poll-mode runners (self-hosted / VM groups).
	// Server-reconciled pools (DOKS/LKE) install the operator agent-only with
	// the poller disabled; there compute converges replicas directly via the
	// cluster API, and running the poller would reap compute's resources as
	// orphans (it polls an empty desired set and deletes everything labeled with
	// a replica id). Remote access likewise overrides the poller.
	if computeMode.pollerEnabled {
		if err := mgr.Add(&computecontroller.AppReplicaPoller{
			Client:          k8sClient,
			Log:             ctrl.Log.WithName("controllers").WithName("AppReplicaPoller"),
			Namespace:       opts.namespace,
			K8sOpName:       opts.ReleaseName,
			K8sOpNamespace:  opts.namespace,
			RunnerAPI:       computeRunnerClient,
			ComputeMeta:     computeMeta,
			PollingInterval: 3 * time.Second,
		}); err != nil {
			return fmt.Errorf("unable to add AppReplicaPoller: %w", err)
		}
	} else {
		setupLog.Info("app-replica poller disabled (not a poll-mode compute runner)")
	}

	// Always register the legacy finalizer sweeper. It strips ngrok finalizers
	// from v1alpha1 objects so 1.1 can delete the legacy CRDs, and skips any
	// legacy CRD that isn't installed. It runs during drain too: removing
	// finalizers only helps a drain finish.
	if err := (&legacy.FinalizerSweeper{
		Client: mgr.GetClient(),
		Log:    ctrl.Log.WithName("controllers").WithName("LegacyFinalizerSweeper"),
	}).SetupWithManager(mgr); err != nil {
		return fmt.Errorf("unable to create legacy finalizer sweeper: %w", err)
	}

	// register healthchecks
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		return fmt.Errorf("error setting up readyz check: %w", err)
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		return fmt.Errorf("error setting up health check: %w", err)
	}

	setupLog.Info("starting api-manager in normal mode")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		return fmt.Errorf("error starting api-manager: %w", err)
	}

	return nil
}

// loadManager loads the controller-runtime manager with the provided options
func loadManager(k8sConfig *rest.Config, opts apiManagerOpts) (manager.Manager, error) {
	discoveryClient, err := discovery.NewDiscoveryClientForConfig(k8sConfig)
	if err != nil {
		return nil, fmt.Errorf("unable to create discovery client: %w", err)
	}
	legacyKinds, err := installedKinds(discoveryClient, legacyCachePins)
	if err != nil {
		return nil, err
	}

	options := ctrl.Options{
		Scheme: scheme,
		Metrics: server.Options{
			BindAddress: opts.MetricsAddr,
		},
		WebhookServer:          webhook.NewServer(webhook.Options{Port: 9443}),
		HealthProbeBindAddress: opts.ProbeAddr,
		LeaderElection:         opts.electionID != "",
		LeaderElectionID:       opts.electionID,

		Cache: managerCacheOptions(opts, legacyKinds),
	}

	mgr, err := ctrl.NewManager(k8sConfig, options)
	if err != nil {
		return nil, fmt.Errorf("unable to start api-manager: %w", err)
	}

	return mgr, nil
}

// legacyCachePins are the legacy kinds the finalizer sweeper (internal/legacy)
// watches whose objects live only in the release namespace. Each is pinned
// there, or the sweeper would miss it under a watch namespace and otherwise
// list it cluster-wide, which the release-namespace Role does not allow.
// LEGACY: drop with the legacy CRDs in 1.1.
var legacyCachePins = []schema.GroupVersionKind{
	{Group: "ngrok.k8s.ngrok.com", Version: "v1alpha1", Kind: "KubernetesOperator"},
	legacy.BoundEndpointGVK,
}

// installedKinds returns the kinds in gvks whose CRD the API server serves.
// The cache resolves every ByObject entry when the manager is built, so pinning
// a kind whose CRD is gone would stop the manager from starting, before the
// sweeper's own missing-CRD skip runs.
func installedKinds(dc discovery.DiscoveryInterface, gvks []schema.GroupVersionKind) ([]schema.GroupVersionKind, error) {
	var installed []schema.GroupVersionKind
	for _, gvk := range gvks {
		resources, err := dc.ServerResourcesForGroupVersion(gvk.GroupVersion().String())
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("looking up %s: %w", gvk.GroupVersion(), err)
		}
		for _, r := range resources.APIResources {
			if r.Kind == gvk.Kind {
				installed = append(installed, gvk)
				break
			}
		}
	}
	return installed, nil
}

func managerCacheOptions(opts apiManagerOpts, legacyKinds []schema.GroupVersionKind) cache.Options {
	// The KubernetesOperator CR is a singleton owned by the operator and always
	// lives in the release namespace, regardless of `watchNamespace`. Pin its
	// cache scope to the release namespace so the controller can always list/watch
	// it, and so RBAC for it can stay narrowly scoped to the release namespace.
	o := cache.Options{
		ByObject: map[client.Object]cache.ByObject{
			&ngrokv1.KubernetesOperator{}: {
				Namespaces: map[string]cache.Config{
					opts.namespace: {},
				},
			},
		},
	}
	for _, gvk := range legacyKinds {
		obj := &metav1.PartialObjectMetadata{}
		obj.SetGroupVersionKind(gvk)
		o.ByObject[obj] = cache.ByObject{
			Namespaces: map[string]cache.Config{opts.namespace: {}},
		}
	}
	if opts.ingressWatchNamespace != "" {
		o.DefaultNamespaces = map[string]cache.Config{
			opts.ingressWatchNamespace: {},
		}
	}
	if opts.enableFeaturePrivateEndpoints {
		o.ByObject[&ngrokv1.PrivateEndpoint{}] = cache.ByObject{
			Namespaces: map[string]cache.Config{opts.namespace: {}},
		}
		// The shared and per-hostname Services live in the operator namespace.
		if opts.ingressWatchNamespace != "" && opts.ingressWatchNamespace != opts.namespace {
			o.ByObject[&corev1.Service{}] = cache.ByObject{
				Namespaces: map[string]cache.Config{
					opts.ingressWatchNamespace: {},
					opts.namespace:             {},
				},
			}
		}
	}
	return o
}

// loadNgrokClientset loads the ngrok API clientset from the environment and managerOpts
func loadNgrokClientset(ctx context.Context, opts apiManagerOpts) (ngrokapi.Clientset, *ngrok.ClientConfig, error) {
	accessToken, ok := os.LookupEnv("NGROK_ACCESS_TOKEN")
	if !ok {
		return nil, nil, errors.New("NGROK_ACCESS_TOKEN environment variable should be set, but was not")
	}

	clientConfigOpts := []ngrok.ClientConfigOption{
		ngrok.WithUserAgent(version.GetUserAgent()),
	}

	ngrokClientConfig := ngrok.NewClientConfig(accessToken, clientConfigOpts...)
	if opts.apiURL != "" {
		u, err := url.Parse(opts.apiURL)
		if err != nil {
			setupLog.Error(err, "api-url must be a valid ngrok API URL")
		}
		ngrokClientConfig.BaseURL = u
	}
	setupLog.Info("configured API client", "base_url", ngrokClientConfig.BaseURL)

	ngrokClientset := ngrokapi.NewClientSet(ngrokClientConfig)

	// validate the access token works with the ngrok API
	// by making a dummy request to list endpoints
	// and checking for errors
	iter := ngrokClientset.Endpoints().List(&ngrok.Paging{Limit: new("1")})
	iter.Next(ctx)
	if iter.Err() != nil {
		return nil, nil, fmt.Errorf("Unable to verify access token: %w", iter.Err())
	}

	return ngrokClientset, ngrokClientConfig, nil
}

// getK8sResourceDriver returns a new Driver instance that is seeded with the current state of the cluster.
func getK8sResourceDriver(ctx context.Context, mgr manager.Manager, options apiManagerOpts, tcpRouteCRDInstalled, tlsRouteCRDInstalled bool, defaultDomainReclaimPolicy ngrokv1.DomainReclaimPolicy, drainState managerdriver.DrainState) (*managerdriver.Driver, error) {
	logger := mgr.GetLogger().WithName("cache-store-driver")

	driverOpts := []managerdriver.DriverOpt{
		managerdriver.WithGatewayEnabled(options.enableFeatureGateway),
		managerdriver.WithGatewayControllerName(string(gatewaycontroller.ControllerName)),
		managerdriver.WithClusterDomain(options.clusterDomain),
		managerdriver.WithDisableGatewayReferenceGrants(options.disableGatewayReferenceGrants),
		managerdriver.WithDefaultDomainReclaimPolicy(defaultDomainReclaimPolicy),
		managerdriver.WithEventRecorder(mgr.GetEventRecorder("k8s-resource-driver")),
		managerdriver.WithDrainState(drainState),
	}

	if tcpRouteCRDInstalled {
		driverOpts = append(driverOpts, managerdriver.WithGatewayTCPRouteEnabled(true))
	}

	if tlsRouteCRDInstalled {
		driverOpts = append(driverOpts, managerdriver.WithGatewayTLSRouteEnabled(true))
	}

	d := managerdriver.NewDriver(
		logger,
		mgr.GetScheme(),
		options.ingressControllerName,
		types.NamespacedName{
			Namespace: options.namespace,
			Name:      options.ManagerName,
		},
		driverOpts...,
	)
	if len(options.ngrokMetadata) > 0 {
		d.WithNgrokMetadata(options.ngrokMetadata)
	}

	var seedOpts []client.ListOption
	if options.ingressWatchNamespace != "" {
		seedOpts = append(seedOpts, client.InNamespace(options.ingressWatchNamespace))
	}
	if err := d.Seed(ctx, mgr.GetAPIReader(), seedOpts...); err != nil {
		return nil, fmt.Errorf("unable to seed cache store: %w", err)
	}

	d.PrintState(setupLog)

	return d, nil
}

// enableIngressFeatureSet enables the Ingress feature set for the operator
func enableIngressFeatureSet(_ context.Context, opts apiManagerOpts, mgr ctrl.Manager, driver *managerdriver.Driver, ngrokClientset ngrokapi.Clientset, defaultDomainReclaimPolicy ngrokv1.DomainReclaimPolicy, drainState controller.DrainState) error {
	controllerLabels := labels.NewControllerLabelValues(opts.namespace, opts.ManagerName)

	if err := (&ingresscontroller.IngressReconciler{
		Client:     mgr.GetClient(),
		Log:        ctrl.Log.WithName("controllers").WithName("ingress"),
		Scheme:     mgr.GetScheme(),
		Recorder:   mgr.GetEventRecorder("ingress-controller"),
		Namespace:  opts.namespace,
		Driver:     driver,
		DrainState: drainState,
	}).SetupWithManager(mgr); err != nil {
		return fmt.Errorf("unable to create ingress controller: %w", err)
	}

	if err := (&servicecontroller.ServiceReconciler{
		Client:           mgr.GetClient(),
		Log:              ctrl.Log.WithName("controllers").WithName("service"),
		Scheme:           mgr.GetScheme(),
		Recorder:         mgr.GetEventRecorder("service-controller"),
		ControllerLabels: controllerLabels,
		ClusterDomain:    opts.clusterDomain,
		// TODO(stacks): Once we have a way to support unqualified tcp addresses(i.e. 'tcp://') in the Cloud & Agent Endpoint CRs,
		// we can remove this. It feels weird to have this here since the ServiceReconciler should only be performing translations
		// and not dependent on the ngrok API.
		TCPAddresses: ngrokClientset.TCPAddresses(),
		DrainState:   drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Service")
		os.Exit(1)
	}

	if err := (&ngrokcontroller.DomainReconciler{
		Client:        mgr.GetClient(),
		Log:           ctrl.Log.WithName("controllers").WithName("domain"),
		Scheme:        mgr.GetScheme(),
		Recorder:      mgr.GetEventRecorder("domain-controller"),
		DomainsClient: ngrokClientset.Domains(),
		DrainState:    drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Domain")
		os.Exit(1)
	}

	if err := (&ngrokcontroller.IPPolicyReconciler{
		Client:              mgr.GetClient(),
		Log:                 ctrl.Log.WithName("controllers").WithName("ip-policy"),
		Scheme:              mgr.GetScheme(),
		Recorder:            mgr.GetEventRecorder("ip-policy-controller"),
		IPPoliciesClient:    ngrokClientset.IPPolicies(),
		IPPolicyRulesClient: ngrokClientset.IPPolicyRules(),
		DrainState:          drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "IPPolicy")
		os.Exit(1)
	}

	if err := (&ngrokcontroller.TrafficPolicyReconciler{
		Client:   mgr.GetClient(),
		Log:      ctrl.Log.WithName("controllers").WithName("traffic-policy"),
		Scheme:   mgr.GetScheme(),
		Recorder: mgr.GetEventRecorder("policy-controller"),
		Driver:   driver,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "TrafficPolicy")
		os.Exit(1)
	}

	if err := (&ngrokcontroller.CloudEndpointReconciler{
		Client:                     mgr.GetClient(),
		Log:                        ctrl.Log.WithName("controllers").WithName("cloud-endpoint"),
		Scheme:                     mgr.GetScheme(),
		Recorder:                   mgr.GetEventRecorder("cloud-endpoint-controller"),
		NgrokClientset:             ngrokClientset,
		DefaultDomainReclaimPolicy: new(defaultDomainReclaimPolicy),
		ControllerLabels:           controllerLabels,
		DrainState:                 drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "CloudEndpoint")
		os.Exit(1)
	}

	return nil
}

// enableGatewayFeatureSet enables the Gateway feature set for the operator
func enableGatewayFeatureSet(_ context.Context, opts apiManagerOpts, mgr ctrl.Manager, driver *managerdriver.Driver, _ ngrokapi.Clientset, tcpRouteCRDInstalled, tlsRouteCRDInstalled bool, drainState controller.DrainState) error {
	if err := (&gatewaycontroller.GatewayClassReconciler{
		Client:   mgr.GetClient(),
		Log:      ctrl.Log.WithName("controllers").WithName("GatewayClass"),
		Scheme:   mgr.GetScheme(),
		Recorder: mgr.GetEventRecorder("gateway-class"),
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "GatewayClass")
		os.Exit(1)
	}

	if err := (&gatewaycontroller.GatewayReconciler{
		Client:     mgr.GetClient(),
		Log:        ctrl.Log.WithName("controllers").WithName("Gateway"),
		Scheme:     mgr.GetScheme(),
		Recorder:   mgr.GetEventRecorder("gateway-controller"),
		Driver:     driver,
		DrainState: drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Gateway")
		os.Exit(1)
	}

	if err := (&gatewaycontroller.HTTPRouteReconciler{
		Client:     mgr.GetClient(),
		Log:        ctrl.Log.WithName("controllers").WithName("Gateway"),
		Scheme:     mgr.GetScheme(),
		Recorder:   mgr.GetEventRecorder("gateway-controller"),
		Driver:     driver,
		DrainState: drainState,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "HTTPRoute")
		os.Exit(1)
	}

	if tcpRouteCRDInstalled {
		if err := (&gatewaycontroller.TCPRouteReconciler{
			Client:     mgr.GetClient(),
			Log:        ctrl.Log.WithName("controllers").WithName("TCPRoute"),
			Scheme:     mgr.GetScheme(),
			Recorder:   mgr.GetEventRecorder("tcp-route"),
			Driver:     driver,
			DrainState: drainState,
		}).SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "TCPRoute")
			os.Exit(1)
		}
	}

	if tlsRouteCRDInstalled {
		if err := (&gatewaycontroller.TLSRouteReconciler{
			Client:     mgr.GetClient(),
			Log:        ctrl.Log.WithName("controllers").WithName("TLSRoute"),
			Scheme:     mgr.GetScheme(),
			Recorder:   mgr.GetEventRecorder("tls-route"),
			Driver:     driver,
			DrainState: drainState,
		}).SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "TLSRoute")
			os.Exit(1)
		}
	}

	// Even if we aren't using ReferenceGrants, watch namespaces for Gateway.Listeners.AllowedRoutes.Namespaces
	if err := (&gatewaycontroller.NamespaceReconciler{
		Client:   mgr.GetClient(),
		Log:      ctrl.Log.WithName("controllers").WithName("Gateway"),
		Scheme:   mgr.GetScheme(),
		Recorder: mgr.GetEventRecorder("gateway-controller"),
		Driver:   driver,
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "Namespace")
		os.Exit(1)
	}

	// Start a controller for ReferenceGrants unless they are disabled
	if !opts.disableGatewayReferenceGrants {
		if err := (&gatewaycontroller.ReferenceGrantReconciler{
			Client:   mgr.GetClient(),
			Log:      ctrl.Log.WithName("controllers").WithName("Gateway"),
			Scheme:   mgr.GetScheme(),
			Recorder: mgr.GetEventRecorder("gateway-controller"),
			Driver:   driver,
		}).SetupWithManager(mgr); err != nil {
			setupLog.Error(err, "unable to create controller", "controller", "ReferenceGrant")
			os.Exit(1)
		}
	}

	return nil
}

// enablePrivateEndpointsFeatureSet mirrors private endpoints into the cluster
// for the private-endpoint-forwarder.
func enablePrivateEndpointsFeatureSet(opts apiManagerOpts, mgr ctrl.Manager, ngrokClientset ngrokapi.Clientset) error {
	if err := (&privateendpointscontroller.PrivateEndpointReconciler{
		Client:            mgr.GetClient(),
		APIReader:         mgr.GetAPIReader(),
		Log:               ctrl.Log.WithName("controllers").WithName("PrivateEndpoint"),
		Namespace:         opts.namespace,
		ForwarderSelector: map[string]string{"app.kubernetes.io/component": pe.ForwarderComponent},
		PortMin:           20000,
		PortMax:           20999,
	}).SetupWithManager(mgr); err != nil {
		return fmt.Errorf("setting up PrivateEndpoint controller: %w", err)
	}
	return mgr.Add(&privateendpointscontroller.PrivateEndpointPoller{
		Client:    mgr.GetClient(),
		Log:       ctrl.Log.WithName("controllers").WithName("PrivateEndpointPoller"),
		Recorder:  mgr.GetEventRecorder("private-endpoint-poller"),
		Namespace: opts.namespace,
		Endpoints: ngrokClientset.Endpoints(),
		Interval:  10 * time.Second,
	})
}

func createKubernetesOperator(ctx context.Context, client client.Client, opts apiManagerOpts) error {
	k8sOperator := &ngrokv1.KubernetesOperator{
		Name:      opts.ReleaseName,
		Namespace: opts.namespace,
	}
	_, err := controllerutil.CreateOrUpdate(ctx, client, k8sOperator, func() error {
		k8sOperator.Spec = ngrokv1.KubernetesOperatorSpec{
			Description: opts.description,
			Deployment: &ngrokv1.KubernetesOperatorDeployment{
				Name:      opts.ReleaseName,
				Namespace: opts.namespace,
				Version:   version.GetVersion(),
			},
			Region: opts.region,
			Drain: &ngrokv1.DrainConfig{
				Policy: opts.drainPolicy,
			},
		}

		features := []string{}
		if opts.enableFeatureIngress {
			features = append(features, ngrokv1.KubernetesOperatorFeatureIngress)
		}

		if opts.enableFeatureGateway {
			features = append(features, ngrokv1.KubernetesOperatorFeatureGateway)
		}

		k8sOperator.Spec.EnabledFeatures = features

		setupLog.Info("created KubernetesOperator", "name", k8sOperator.Name, "namespace", k8sOperator.Namespace)
		return nil
	})
	return err
}

type computeMode struct {
	pollerEnabled               bool
	legacyEnabledConfigured     bool
	remoteAccessOverridesPoller bool
}

// resolveComputeMode selects exactly one Compute reconciliation mode. Remote
// access takes precedence over polling. compute.poller.enabled takes precedence
// over the deprecated compute.enabled field.
func resolveComputeMode(computeMetadataJSON string, remoteAccessEnabled bool) computeMode {
	if computeMetadataJSON == "" {
		return computeMode{}
	}
	var meta struct {
		Enabled *bool `json:"enabled"`
		Poller  *struct {
			Enabled *bool `json:"enabled"`
		} `json:"poller"`
	}
	if err := json.Unmarshal([]byte(computeMetadataJSON), &meta); err != nil {
		return computeMode{}
	}

	pollerRequested := true // Preserve legacy compute metadata behavior.
	if meta.Poller != nil && meta.Poller.Enabled != nil {
		pollerRequested = *meta.Poller.Enabled
	} else if meta.Enabled != nil {
		pollerRequested = *meta.Enabled
	}

	return computeMode{
		pollerEnabled:               pollerRequested && !remoteAccessEnabled,
		legacyEnabledConfigured:     meta.Enabled != nil,
		remoteAccessOverridesPoller: pollerRequested && remoteAccessEnabled,
	}
}

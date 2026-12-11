package agent

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"

	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/controller/labels"
	domainpkg "github.com/ngrok/ngrok-operator/internal/domain"
	trafficpolicypkg "github.com/ngrok/ngrok-operator/internal/trafficpolicy"
	"github.com/ngrok/ngrok-operator/pkg/agent"
)

// Every agent replica binds every AgentEndpoint, but only the one that
// removes the finalizer sees the object being deleted. The suite's manager is
// one replica; a second reconciler with its own driver is another.
var _ = Describe("AgentEndpoint with several agent replicas", func() {
	const (
		timeout  = 15 * time.Second
		interval = 250 * time.Millisecond
		name     = "multi-replica"
		url      = "tcp://1.tcp.ngrok.io:20003"
	)

	It("closes the tunnel on every replica when the object is deleted", func(ctx SpecContext) {
		namespace := "replicas-" + RandomString(8)
		Expect(k8sClient.Create(ctx, &corev1.Namespace{Name: namespace})).To(Succeed())
		DeferCleanup(func(ctx SpecContext) {
			Expect(k8sClient.Delete(ctx, &corev1.Namespace{Name: namespace})).To(Succeed())
		})

		key := client.ObjectKey{Namespace: namespace, Name: name}
		tunnel := namespace + "/" + name
		envMockDriver.SetEndpointResult(tunnel, &agent.EndpointResult{URL: url})

		otherDriver := agent.NewMockAgentDriver()
		otherDriver.SetEndpointResult(tunnel, &agent.EndpointResult{URL: url})
		recorder := envMgr.GetEventRecorder("other-replica")
		controllerLabels := labels.NewControllerLabelValues(controllerNamespace, controllerName)
		dm, err := domainpkg.NewManager(k8sClient, recorder, domainpkg.WithControllerLabels(controllerLabels))
		Expect(err).NotTo(HaveOccurred())
		other := &AgentEndpointReconciler{
			Client:               k8sClient,
			APIReader:            k8sClient,
			Log:                  logf.Log.WithName("other-replica"),
			Recorder:             recorder,
			AgentDriver:          otherDriver,
			ControllerLabels:     controllerLabels,
			DomainManager:        dm,
			TrafficPolicyManager: trafficpolicypkg.NewManager(k8sClient, recorder),
		}
		// The other replica's manager is never started. The test drives its
		// reconciler by hand, so it sees the delete only as a missing object.
		otherMgr, err := ctrl.NewManager(cfg, ctrl.Options{
			Scheme:  scheme.Scheme,
			Metrics: server.Options{BindAddress: "0"},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(other.SetupWithManagerNamed(otherMgr, "other-replica")).To(Succeed())

		aep := &ngrokv1.AgentEndpoint{
			Name:      name,
			Namespace: namespace,
			Spec: ngrokv1.AgentEndpointSpec{
				URL:      url,
				Upstream: ngrokv1.EndpointUpstream{URL: "http://svc:80"},
			},
		}
		Expect(k8sClient.Create(ctx, aep)).To(Succeed())

		By("binding the tunnel on the other replica too")
		Eventually(func() error {
			_, err := other.Reconcile(ctx, ctrl.Request{NamespacedName: key})
			return err
		}, timeout, interval).Should(Succeed())
		Expect(otherDriver.CreateCalls).NotTo(BeEmpty())

		By("letting the suite's replica process the delete")
		Expect(k8sClient.Delete(ctx, aep)).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, key, &ngrokv1.AgentEndpoint{}))
		}, timeout, interval).Should(BeTrue())

		_, err = other.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		Expect(err).NotTo(HaveOccurred())
		Expect(otherDriver.DeleteCalls).To(ContainElement(agent.DeleteCall{Name: tunnel}))
	})

	It("keeps the tunnel when only its cache has lost the object", func(ctx SpecContext) {
		namespace := "replicas-" + RandomString(8)
		Expect(k8sClient.Create(ctx, &corev1.Namespace{Name: namespace})).To(Succeed())
		DeferCleanup(func(ctx SpecContext) {
			Expect(k8sClient.Delete(ctx, &corev1.Namespace{Name: namespace})).To(Succeed())
		})

		aep := &ngrokv1.AgentEndpoint{
			Name:      name,
			Namespace: namespace,
			Spec: ngrokv1.AgentEndpointSpec{
				URL:      url,
				Upstream: ngrokv1.EndpointUpstream{URL: "http://svc:80"},
			},
		}
		Expect(k8sClient.Create(ctx, aep)).To(Succeed())

		// A cache that hasn't seen the object yet reports NotFound, but the API
		// server still has it.
		apiClient, err := client.NewWithWatch(cfg, client.Options{Scheme: scheme.Scheme})
		Expect(err).NotTo(HaveOccurred())
		staleCache := interceptor.NewClient(apiClient, interceptor.Funcs{
			Get: func(_ context.Context, _ client.WithWatch, key client.ObjectKey, _ client.Object, _ ...client.GetOption) error {
				return apierrors.NewNotFound(ngrokv1.GroupVersion.WithResource("agentendpoints").GroupResource(), key.Name)
			},
		})
		// Reconcile stops at the NotFound check and never reaches
		// BaseController, so this reconciler needs no SetupWithManager.
		driver := agent.NewMockAgentDriver()
		r := &AgentEndpointReconciler{
			Client:      staleCache,
			APIReader:   k8sClient,
			Log:         logf.Log.WithName("stale-replica"),
			AgentDriver: driver,
		}

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(aep)})
		Expect(err).NotTo(HaveOccurred())
		Expect(driver.DeleteCalls).To(BeEmpty())
	})
})

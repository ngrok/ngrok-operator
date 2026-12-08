package legacy

import (
	"context"
	"testing"

	"github.com/ngrok/ngrok-operator/internal/testutils"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

// The suite deliberately registers no ngrok Go types: the sweeper must work
// with the legacy kinds known only by GroupVersionKind.

const (
	// sweptNamespace is the only namespace the running sweeper watches.
	sweptNamespace = "swept"
	// heldNamespace is outside the running sweeper's cache. Tests that need a
	// deleting object that still holds an ngrok finalizer set it up here and
	// drive a kindSweeper by hand against the API server.
	heldNamespace = "held"
)

// notInstalled is a kind with no CRD. Tests inject it through
// FinalizerSweeper.Kinds to check that a missing legacy CRD is skipped.
var notInstalled = schema.GroupVersionKind{Group: "widgets.k8s.ngrok.com", Version: "v1alpha1", Kind: "Widget"}

var (
	cfg       *rest.Config
	k8sClient client.Client
	testEnv   *envtest.Environment
	ctx       context.Context
	cancel    context.CancelFunc
)

func TestLegacy(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Legacy Finalizer Sweeper Suite")
}

var _ = BeforeSuite(func() {
	logf.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))
	ctx, cancel = context.WithCancel(context.Background())

	testEnv = &envtest.Environment{
		CRDDirectoryPaths:     []string{testutils.OperatorCRDPath("..", "..")},
		ErrorIfCRDPathMissing: true,
	}
	var err error
	cfg, err = testEnv.Start()
	Expect(err).NotTo(HaveOccurred())

	k8sClient, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())

	for _, ns := range []string{sweptNamespace, heldNamespace} {
		Expect(k8sClient.Create(ctx, &corev1.Namespace{Name: ns})).To(Succeed())
	}

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme:  scheme.Scheme,
		Metrics: server.Options{BindAddress: "0"},
		Cache: cache.Options{
			DefaultNamespaces: map[string]cache.Config{sweptNamespace: {}},
		},
	})
	Expect(err).NotTo(HaveOccurred())

	// The real kinds plus notInstalled, injected for testing: the sweep tests
	// then also show that one missing CRD doesn't stop the others being swept.
	Expect((&FinalizerSweeper{
		Client: mgr.GetClient(),
		Log:    logf.Log.WithName("legacy-finalizer-sweeper"),
		Kinds:  append(append([]schema.GroupVersionKind{}, Kinds...), notInstalled),
	}).SetupWithManager(mgr)).To(Succeed())

	go func() {
		defer GinkgoRecover()
		Expect(mgr.Start(ctx)).To(Succeed())
	}()
})

var _ = AfterSuite(func() {
	cancel()
	Expect(testEnv.Stop()).To(Succeed())
})

package legacy

import (
	"context"
	"os"
	"path/filepath"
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

// The suite installs every CRD except one legacy kind's, NgrokTrafficPolicy.
//
// In production a legacy CRD can be missing: installCRDs=false installs that
// never applied it, or the opt-in legacy CRD removal in 1.0. SetupWithManager
// must then skip that kind instead of failing, or api-manager would not start.
// Leaving one real legacy CRD out lets the suite run SetupWithManager exactly
// as api-manager does, over the real Kinds, with no test-only hook:
//
//   - BeforeSuite's SetupWithManager succeeding is itself the check that a
//     missing CRD is skipped. Without the skip it returns a NoMatch error.
//   - The other kinds' sweep tests, run by that same manager, show that one
//     missing CRD does not stop the rest from being swept.
//
// NgrokTrafficPolicy is the one left out because it is the least special
// kind: it has no remote ID, and every kind takes the same "remove the keys"
// path anyway, which the other kinds' tests cover.
const (
	notInstalledKind = "NgrokTrafficPolicy"
	notInstalledCRD  = "ngrok.k8s.ngrok.com_ngroktrafficpolicies.yaml"
)

// installedKinds is Kinds without the one whose CRD the suite leaves out.
func installedKinds() []schema.GroupVersionKind {
	var kinds []schema.GroupVersionKind
	for _, k := range Kinds {
		if k.Kind != notInstalledKind {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

// crdFilesExcept lists the CRD manifests in dir, leaving out skip.
func crdFilesExcept(dir, skip string) []string {
	GinkgoHelper()
	entries, err := os.ReadDir(dir)
	Expect(err).NotTo(HaveOccurred())
	var files []string
	found := false
	for _, e := range entries {
		switch {
		case e.Name() == skip:
			found = true
		case filepath.Ext(e.Name()) == ".yaml":
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	// If the file is renamed, the suite would install every CRD and the
	// not-installed check would pass for the wrong reason.
	Expect(found).To(BeTrue(), "CRD file %s not found in %s", skip, dir)
	return files
}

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
		CRDInstallOptions: envtest.CRDInstallOptions{
			Paths:              crdFilesExcept(testutils.OperatorCRDPath("..", ".."), notInstalledCRD),
			ErrorIfPathMissing: true,
		},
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

	// Set up exactly as cmd/api-manager.go does. This succeeds only because
	// the sweeper skips the NgrokTrafficPolicy kind, whose CRD is not installed.
	Expect((&FinalizerSweeper{
		Client: mgr.GetClient(),
		Log:    logf.Log.WithName("legacy-finalizer-sweeper"),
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

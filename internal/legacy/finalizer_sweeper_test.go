package legacy

import (
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/rand"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/config"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

const (
	foreignFinalizer = "example.com/keep"

	timeout  = 10 * time.Second
	interval = 100 * time.Millisecond
)

var boundEndpointGVK = schema.GroupVersionKind{Group: "bindings.k8s.ngrok.com", Version: "v1alpha1", Kind: "BoundEndpoint"}

// specFor returns a spec that passes the CRD's validation for gvk.
func specFor(gvk schema.GroupVersionKind, name string) map[string]any {
	switch gvk.Kind {
	case "AgentEndpoint":
		return map[string]any{
			"url":      "https://" + name + ".example.com",
			"upstream": map[string]any{"url": "http://upstream:80"},
		}
	case "CloudEndpoint":
		return map[string]any{"url": "https://" + name + ".example.com"}
	case "Domain":
		return map[string]any{"domain": name + ".example.com"}
	case "BoundEndpoint":
		return map[string]any{
			"endpointURL": "http://" + name + ".default:80",
			"port":        int64(10000),
			"scheme":      "http",
			"target": map[string]any{
				"namespace": "default",
				"port":      int64(80),
				"protocol":  "TCP",
				"service":   name,
			},
		}
	default:
		return map[string]any{}
	}
}

func newObject(gvk schema.GroupVersionKind, namespace, name string, finalizers ...string) *unstructured.Unstructured {
	obj := newUnstructured(gvk)
	obj.SetNamespace(namespace)
	obj.SetName(name)
	obj.SetFinalizers(finalizers)
	Expect(unstructured.SetNestedMap(obj.Object, specFor(gvk, name), "spec")).To(Succeed())
	return obj
}

func uniqueName(kind string) string {
	return strings.ToLower(kind) + "-" + rand.String(6)
}

func finalizersOf(gvk schema.GroupVersionKind, key client.ObjectKey) func(Gomega) []string {
	return func(g Gomega) []string {
		obj := newUnstructured(gvk)
		g.Expect(k8sClient.Get(ctx, key, obj)).To(Succeed())
		return obj.GetFinalizers()
	}
}

func setStatusID(obj *unstructured.Unstructured, id string) {
	GinkgoHelper()
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
	Expect(unstructured.SetNestedField(obj.Object, id, "status", "id")).To(Succeed())
	Expect(k8sClient.Status().Update(ctx, obj)).To(Succeed())
}

// forceDelete removes every finalizer and deletes obj, so a test leaves
// nothing behind.
func forceDelete(obj *unstructured.Unstructured) {
	GinkgoHelper()
	fresh := newUnstructured(obj.GroupVersionKind())
	err := k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), fresh)
	if apierrors.IsNotFound(err) {
		return
	}
	Expect(err).NotTo(HaveOccurred())
	fresh.SetFinalizers(nil)
	Expect(client.IgnoreNotFound(k8sClient.Update(ctx, fresh))).To(Succeed())
	Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, fresh))).To(Succeed())
}

func kindEntries() []TableEntry {
	var entries []TableEntry
	// Only kinds with an installed CRD can have objects; see suite_test.go.
	for _, k := range installedKinds() {
		entries = append(entries,
			Entry(fmt.Sprintf("%s, %s", k.Legacy.Kind, ngrokFinalizer), k, []string{ngrokFinalizer}),
			Entry(fmt.Sprintf("%s, %s", k.Legacy.Kind, ngrokLegacyFinalizer), k, []string{ngrokLegacyFinalizer}),
			Entry(fmt.Sprintf("%s, both keys", k.Legacy.Kind), k, []string{ngrokFinalizer, ngrokLegacyFinalizer}),
		)
	}
	return entries
}

var _ = Describe("FinalizerSweeper", func() {
	DescribeTable("removes ngrok finalizers from a live legacy object and keeps foreign ones",
		func(k Kind, ngrokKeys []string) {
			obj := newObject(k.Legacy, sweptNamespace, uniqueName(k.Legacy.Kind), append([]string{foreignFinalizer}, ngrokKeys...)...)
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())
			DeferCleanup(forceDelete, obj)

			Eventually(finalizersOf(k.Legacy, client.ObjectKeyFromObject(obj)), timeout, interval).
				Should(Equal([]string{foreignFinalizer}))
		},
		kindEntries(),
	)

	It("removes a finalizer added back after the sweep", func() {
		k := Kinds[0]
		obj := newObject(k.Legacy, sweptNamespace, uniqueName(k.Legacy.Kind), ngrokFinalizer)
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(forceDelete, obj)
		key := client.ObjectKeyFromObject(obj)

		Eventually(finalizersOf(k.Legacy, key), timeout, interval).Should(BeEmpty())

		By("re-adding the finalizer, as a 0.25 pod would")
		Expect(k8sClient.Get(ctx, key, obj)).To(Succeed())
		obj.SetFinalizers([]string{ngrokFinalizer})
		Expect(k8sClient.Update(ctx, obj)).To(Succeed())

		Eventually(finalizersOf(k.Legacy, key), timeout, interval).Should(BeEmpty())
	})

	It("leaves BoundEndpoint alone", func() {
		obj := newObject(boundEndpointGVK, sweptNamespace, uniqueName("boundendpoint"), ngrokFinalizer)
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(forceDelete, obj)

		Consistently(finalizersOf(boundEndpointGVK, client.ObjectKeyFromObject(obj)), 2*time.Second, interval).
			Should(Equal([]string{ngrokFinalizer}))
	})

	It("skips a kind whose CRD is not installed", func() {
		// The suite leaves the NgrokTrafficPolicy CRD out (see suite_test.go),
		// so this is the real case of api-manager starting without a legacy
		// CRD. First make sure the CRD really is missing, so the setup below
		// can't pass just because someone installed it.
		//
		// controller-runtime requires controller names to be unique within a
		// process, and the suite's manager already registered the sweeper's
		// controllers under these names. This manager is never started, so
		// turning off that check here is safe.
		mgr, err := ctrl.NewManager(cfg, ctrl.Options{
			Metrics:    server.Options{BindAddress: "0"},
			Controller: config.Controller{SkipNameValidation: ptr.To(true)},
		})
		Expect(err).NotTo(HaveOccurred())
		k := kindByName(notInstalledKind)
		_, err = mgr.GetRESTMapper().RESTMapping(k.Legacy.GroupKind(), k.Legacy.Version)
		Expect(meta.IsNoMatchError(err)).To(BeTrue(), "expected the %s CRD to be missing, got %v", k.Legacy.Kind, err)

		// Setup goes over every kind in Kinds and must skip the missing one
		// instead of returning its NoMatch error. The sweep tests above, run
		// by the suite's manager, show the other kinds are still swept.
		Expect((&FinalizerSweeper{
			Client:    mgr.GetClient(),
			APIReader: mgr.GetAPIReader(),
			Log:       logf.Log,
		}).SetupWithManager(mgr)).To(Succeed())
	})

	Context("a deleting legacy object with a remote ID", func() {
		// These objects live outside the running sweeper's cache, so the
		// deleting state can be set up before any sweep. The test drives the
		// sweeper by hand against the API server.
		sweeper := func(k Kind) *kindSweeper {
			return &kindSweeper{kind: k, client: k8sClient, apiReader: k8sClient, log: logf.Log}
		}

		deletingLegacy := func(k Kind, id string) *unstructured.Unstructured {
			GinkgoHelper()
			obj := newObject(k.Legacy, heldNamespace, uniqueName(k.Legacy.Kind), ngrokFinalizer)
			Expect(k8sClient.Create(ctx, obj)).To(Succeed())
			DeferCleanup(forceDelete, obj)
			setStatusID(obj, id)
			Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
			return obj
		}

		reconcile := func(k Kind, obj client.Object) ctrl.Result {
			GinkgoHelper()
			res, err := sweeper(k).Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(obj)})
			Expect(err).NotTo(HaveOccurred())
			return res
		}

		gone := func(gvk schema.GroupVersionKind, obj client.Object) func() bool {
			return func() bool {
				return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), newUnstructured(gvk)))
			}
		}

		It("waits until the v1 twin holds the ID", func() {
			k := kindByName("IPPolicy")
			legacy := deletingLegacy(k, "ipp_1")

			twin := newObject(k.V1, heldNamespace, legacy.GetName())
			Expect(k8sClient.Create(ctx, twin)).To(Succeed())
			DeferCleanup(forceDelete, twin)

			Expect(reconcile(k, legacy).RequeueAfter).To(Equal(twinWaitRetry))
			Expect(finalizersOf(k.Legacy, client.ObjectKeyFromObject(legacy))(Default)).To(ConsistOf(ngrokFinalizer))

			By("the v1 twin adopting the ID")
			setStatusID(twin, "ipp_1")

			Expect(reconcile(k, legacy)).To(Equal(ctrl.Result{}))
			Eventually(gone(k.Legacy, legacy), timeout, interval).Should(BeTrue())
		})

		It("releases it when there is no v1 twin, leaving the remote resource alone", func() {
			// The sweeper has no ngrok API client at all, so it cannot touch
			// the remote resource; this checks the object is not held forever.
			k := kindByName("CloudEndpoint")
			legacy := deletingLegacy(k, "ep_1")

			Expect(reconcile(k, legacy)).To(Equal(ctrl.Result{}))
			Eventually(gone(k.Legacy, legacy), timeout, interval).Should(BeTrue())
		})

		It("releases a legacy KubernetesOperator without touching the v1 one", func() {
			k := kindByName("KubernetesOperator")
			legacy := deletingLegacy(k, "k8sop_1")

			twin := newObject(k.V1, heldNamespace, legacy.GetName(), ngrokFinalizer)
			Expect(k8sClient.Create(ctx, twin)).To(Succeed())
			DeferCleanup(forceDelete, twin)
			setStatusID(twin, "k8sop_1")
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(twin), twin)).To(Succeed())
			twinVersion := twin.GetResourceVersion()

			Expect(reconcile(k, legacy)).To(Equal(ctrl.Result{}))
			Eventually(gone(k.Legacy, legacy), timeout, interval).Should(BeTrue())

			// Drain starts only when the v1 KubernetesOperator is deleted.
			// Releasing the legacy one must leave the v1 object as it was.
			after := newUnstructured(k.V1)
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(twin), after)).To(Succeed())
			Expect(after.GetResourceVersion()).To(Equal(twinVersion))
			Expect(after.GetDeletionTimestamp()).To(BeNil())
			Expect(after.GetFinalizers()).To(ConsistOf(ngrokFinalizer))
		})
	})
})

func kindByName(kind string) Kind {
	GinkgoHelper()
	for _, k := range Kinds {
		if k.Legacy.Kind == kind {
			return k
		}
	}
	Fail("no legacy kind " + kind)
	return Kind{}
}

package ngrok

import (
	"context"
	"fmt"
	"time"

	"github.com/ngrok/ngrok-api-go/v9"
	commonv1alpha1 "github.com/ngrok/ngrok-operator/api/common/v1alpha1"
	ingressv1alpha1 "github.com/ngrok/ngrok-operator/api/ingress/v1alpha1"
	ngrokv1 "github.com/ngrok/ngrok-operator/api/ngrok/v1"
	"github.com/ngrok/ngrok-operator/internal/ippolicy"
	"github.com/ngrok/ngrok-operator/internal/util"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("IPPolicyReconciler", func() {
	const (
		timeout  = 10 * time.Second
		interval = 250 * time.Millisecond
	)

	var (
		ctx context.Context
	)

	BeforeEach(func() {
		ctx = GinkgoT().Context()
	})

	AfterEach(func() {
		ipPolicyClient.Reset()
	})

	It("creates IPPolicy and configures rules", func() {
		ip := &ingressv1alpha1.IPPolicy{
			Name: "test-ip-policy", Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Metadata: commonv1alpha1.MetadataFromLegacyString("test"),
			},
		}
		ip.Spec.Rules = []ingressv1alpha1.IPPolicyRule{
			{CIDR: "10.0.0.0/8", Action: "allow", Description: "desc1"},
			{CIDR: "192.168.1.0/24", Action: "deny", Description: "desc2"},
		}

		Expect(k8sClient.Create(ctx, ip)).To(Succeed())

		Eventually(func() []string {
			items := ipPolicyRuleClient.Items()
			out := []string{}
			for _, it := range items {
				out = append(out, it.CIDR)
			}
			return out
		}, timeout, interval).Should(ContainElements("10.0.0.0/8", "192.168.1.0/24"))
	})

	It("updates existing rule descriptions", func() {
		ip := &ingressv1alpha1.IPPolicy{
			Name: "test-ip-policy-update", Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Metadata: commonv1alpha1.MetadataFromLegacyString("test"),
			},
		}
		ip.Spec.Rules = []ingressv1alpha1.IPPolicyRule{
			{CIDR: "10.0.0.0/8", Action: "allow", Description: "orig"},
		}

		Expect(k8sClient.Create(ctx, ip)).To(Succeed())

		Eventually(func() []string {
			items := ipPolicyRuleClient.Items()
			out := []string{}
			for _, it := range items {
				out = append(out, it.Description)
			}
			return out
		}, timeout, interval).Should(ContainElement("orig"))

		patch := client.MergeFrom(ip.DeepCopy())
		ip.Spec.Rules[0].Description = "updated"
		Expect(k8sClient.Patch(ctx, ip, patch)).To(Succeed())

		Eventually(func() []string {
			items := ipPolicyRuleClient.Items()
			out := []string{}
			for _, it := range items {
				out = append(out, it.Description)
			}
			return out
		}, timeout, interval).Should(ContainElement("updated"))
	})

	It("deletes obsolete rules", func() {
		ip := &ingressv1alpha1.IPPolicy{
			Name: "test-ip-policy-del", Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Metadata: commonv1alpha1.MetadataFromLegacyString("test"),
			},
		}
		ip.Spec.Rules = []ingressv1alpha1.IPPolicyRule{
			{CIDR: "10.0.0.0/8", Action: "allow", Description: "orig"},
		}

		Expect(k8sClient.Create(ctx, ip)).To(Succeed())

		Eventually(func() []string {
			items := ipPolicyRuleClient.Items()
			out := []string{}
			for _, it := range items {
				out = append(out, it.CIDR)
			}
			return out
		}, timeout, interval).Should(ContainElement("10.0.0.0/8"))

		patch := client.MergeFrom(ip.DeepCopy())
		ip.Spec.Rules = []ingressv1alpha1.IPPolicyRule{}
		Expect(k8sClient.Patch(ctx, ip, patch)).To(Succeed())

		Eventually(func() int {
			count := 0
			for _, it := range ipPolicyRuleClient.Items() {
				if it.IPPolicy.ID == ip.Status.ID {
					count++
				}
			}
			return count
		}, timeout, interval).Should(Equal(0))
	})

	It("sets Created condition for existing IP Policy", func() {
		By("creating an IP Policy")
		ip := &ingressv1alpha1.IPPolicy{
			Name: "test-existing-policy", Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Metadata: commonv1alpha1.MetadataFromLegacyString("test"),
			},
		}
		ip.Spec.Description = "test-existing"
		Expect(k8sClient.Create(ctx, ip)).To(Succeed())

		By("waiting for the IP Policy to be created")
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyCreated, metav1.ConditionTrue)
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyReady, metav1.ConditionTrue)

		By("clearning the status conditions to simulate existing ip policy")
		Eventually(func(g Gomega) {
			err := k8sClient.Get(ctx, client.ObjectKeyFromObject(ip), ip)
			g.Expect(err).NotTo(HaveOccurred())

			ip.Status.Conditions = []metav1.Condition{}
			err = k8sClient.Status().Update(ctx, ip)
			g.Expect(err).NotTo(HaveOccurred())
		}, timeout, interval).Should(Succeed())

		By("touching an annotation to trigger a reconcile, since status-only changes are now filtered")
		Eventually(func(g Gomega) {
			err := k8sClient.Get(ctx, client.ObjectKeyFromObject(ip), ip)
			g.Expect(err).NotTo(HaveOccurred())

			if ip.Annotations == nil {
				ip.Annotations = map[string]string{}
			}
			ip.Annotations["test.k8s.ngrok.com/force-reconcile"] = "1"
			err = k8sClient.Update(ctx, ip)
			g.Expect(err).NotTo(HaveOccurred())
		}, timeout, interval).Should(Succeed())

		By("verifying the created and ready conditions are set again")
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyCreated, metav1.ConditionTrue)
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyReady, metav1.ConditionTrue)
	})

	It("sets Created condition for existing IP Policy with rules", func() {
		By("creating an IPPolicy resource with rules")
		ip := &ingressv1alpha1.IPPolicy{
			Name: "test-existing-policy-rules", Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Metadata: commonv1alpha1.MetadataFromLegacyString("test"),
			},
		}
		ip.Spec.Description = "test-with-rules"
		ip.Spec.Rules = []ingressv1alpha1.IPPolicyRule{{CIDR: "10.0.0.0/8", Action: "allow"}}
		Expect(k8sClient.Create(ctx, ip)).To(Succeed())

		By("waiting for the IP Policy to be created")
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyCreated, metav1.ConditionTrue)
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyReady, metav1.ConditionTrue)
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyRulesConfigured, metav1.ConditionTrue)

		By("clearing the status conditions to simulate an existing ip policy")
		Eventually(func(g Gomega) {
			err := k8sClient.Get(ctx, client.ObjectKeyFromObject(ip), ip)
			g.Expect(err).NotTo(HaveOccurred())

			ip.Status.Conditions = []metav1.Condition{}
			err = k8sClient.Status().Update(ctx, ip)
			g.Expect(err).NotTo(HaveOccurred())
		}, timeout, interval).Should(Succeed())

		By("touching an annotation to trigger a reconcile, since status-only changes are now filtered")
		Eventually(func(g Gomega) {
			err := k8sClient.Get(ctx, client.ObjectKeyFromObject(ip), ip)
			g.Expect(err).NotTo(HaveOccurred())

			if ip.Annotations == nil {
				ip.Annotations = map[string]string{}
			}
			ip.Annotations["test.k8s.ngrok.com/force-reconcile"] = "1"
			err = k8sClient.Update(ctx, ip)
			g.Expect(err).NotTo(HaveOccurred())
		}, timeout, interval).Should(Succeed())

		By("verifying the created, rules configured, and ready conditions are set again")
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyCreated, metav1.ConditionTrue)
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyReady, metav1.ConditionTrue)
		kginkgo.EventuallyIPPolicyHasCondition(ctx, ip, ippolicy.ConditionIPPolicyRulesConfigured, metav1.ConditionTrue)
	})
})

var _ = Describe("IPPolicy schema validation", func() {
	newPolicy := func(name, cidr string) *ingressv1alpha1.IPPolicy {
		return &ingressv1alpha1.IPPolicy{
			Name: name, Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Rules: []ingressv1alpha1.IPPolicyRule{{CIDR: cidr, Action: "allow"}},
			},
		}
	}

	It("accepts valid IPv4 and IPv6 CIDRs", func(ctx SpecContext) {
		for i, cidr := range []string{
			"10.0.0.0/8", "192.168.1.128/25", "0.0.0.0/0",
			"2001:db8::/32", "::/0", "fe80::1/128", "::1/128",
			"1:2:3:4:5:6:7:8/128", "2001:db8:0:0:0:0:2:1/64",
		} {
			ip := newPolicy(fmt.Sprintf("schema-valid-cidr-%d", i), cidr)
			Expect(k8sClient.Create(ctx, ip)).To(Succeed(), "expected CIDR %q to be accepted", cidr)
		}
	})

	It("rejects invalid CIDRs", func(ctx SpecContext) {
		for i, cidr := range []string{
			"10.0.0.1", "not-a-cidr", "10.0.0.0/33", "300.0.0.0/8", "2001:db8::/129", "",
			// malformed compressed/leading/trailing-colon IPv6 forms that a too-loose
			// pattern could otherwise admit
			":::/64", ":/64", "2001:db8:::/32", "1::2::3/64", "::g/64",
		} {
			ip := newPolicy(fmt.Sprintf("schema-invalid-cidr-%d", i), cidr)
			err := k8sClient.Create(ctx, ip)
			Expect(err).To(HaveOccurred(), "expected CIDR %q to be rejected", cidr)
			Expect(err.Error()).To(ContainSubstring("cidr"), "expected error for CIDR %q to mention the cidr field", cidr)
		}
	})
})

// LEGACY-ippolicy-kind: delete this Describe at cleanup, except the
// "serves the canonical kind on its own" spec.
var _ = Describe("IPPolicy migration", func() {
	const (
		timeout  = 10 * time.Second
		interval = 250 * time.Millisecond
	)

	// Each spec gives its policies a unique description, so remote policies
	// left behind by other specs don't affect the counts.
	remotePoliciesWithDescription := func(ctx context.Context, desc string) []*ngrok.IPPolicy {
		var out []*ngrok.IPPolicy
		iter := ipPolicyClient.List(&ngrok.FilteredPaging{})
		for iter.Next(ctx) {
			if iter.Item().Description == desc {
				out = append(out, iter.Item())
			}
		}
		Expect(iter.Err()).NotTo(HaveOccurred())
		return out
	}

	newLegacy := func(name, desc string) *ingressv1alpha1.IPPolicy {
		return &ingressv1alpha1.IPPolicy{
			Name: name, Namespace: "default",
			Spec: ingressv1alpha1.IPPolicySpec{
				Description: desc,
				Rules:       []ingressv1alpha1.IPPolicyRule{{CIDR: "10.0.0.0/8", Action: "allow"}},
			},
		}
	}

	newV1 := func(name, desc string) *ngrokv1.IPPolicy {
		return &ngrokv1.IPPolicy{
			Name: name, Namespace: "default",
			Spec: ngrokv1.IPPolicySpec{
				Description: desc,
				Rules:       []ngrokv1.IPPolicyRule{{CIDR: "10.0.0.0/8", Action: "deny"}},
			},
		}
	}

	idOf := func(ctx context.Context, p ippolicy.IPPolicyResource) func(g Gomega) string {
		return func(g Gomega) string {
			obj := p.DeepCopyObject().(client.Object)
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(p), obj)).To(Succeed())
			return obj.(ippolicy.IPPolicyResource).GetID()
		}
	}

	readyReason := func(ctx context.Context, p ippolicy.IPPolicyResource) func(g Gomega) string {
		return func(g Gomega) string {
			obj := p.DeepCopyObject().(client.Object)
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(p), obj)).To(Succeed())
			c := meta.FindStatusCondition(*obj.(ippolicy.IPPolicyResource).GetConditions(), ippolicy.ConditionIPPolicyReady)
			g.Expect(c).NotTo(BeNil())
			g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
			return c.Reason
		}
	}

	ruleActions := func(id string) func() []string {
		return func() []string {
			var out []string
			for _, r := range ipPolicyRuleClient.Items() {
				if r.IPPolicy.ID == id {
					out = append(out, r.Action)
				}
			}
			return out
		}
	}

	gone := func(ctx context.Context, obj client.Object) func() bool {
		return func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj.DeepCopyObject().(client.Object)))
		}
	}

	It("serves the canonical kind on its own", func(ctx SpecContext) {
		v1 := newV1("mig-v1-only", "mig-v1-only")
		Expect(k8sClient.Create(ctx, v1)).To(Succeed())

		kginkgo.EventuallyIPPolicyHasCondition(ctx, v1, ippolicy.ConditionIPPolicyReady, metav1.ConditionTrue)
		Eventually(idOf(ctx, v1), timeout, interval).ShouldNot(BeEmpty())
		Expect(remotePoliciesWithDescription(ctx, "mig-v1-only")).To(HaveLen(1))

		Expect(k8sClient.Delete(ctx, v1)).To(Succeed())
		Eventually(gone(ctx, v1), timeout, interval).Should(BeTrue())
		Eventually(func() int { return len(remotePoliciesWithDescription(ctx, "mig-v1-only")) }, timeout, interval).Should(BeZero())
	})

	It("adopts the legacy remote policy, then keeps it when the legacy object is deleted", func(ctx SpecContext) {
		legacy := newLegacy("mig-adopt", "mig-adopt")
		Expect(k8sClient.Create(ctx, legacy)).To(Succeed())
		Eventually(idOf(ctx, legacy), timeout, interval).ShouldNot(BeEmpty())
		legacyID := idOf(ctx, legacy)(Default)

		By("applying the re-stamped v1 object")
		v1 := newV1("mig-adopt", "mig-adopt")
		Expect(k8sClient.Create(ctx, v1)).To(Succeed())

		Eventually(idOf(ctx, v1), timeout, interval).Should(Equal(legacyID))
		Eventually(readyReason(ctx, legacy), timeout, interval).Should(Equal(ippolicy.ReasonSupersededByV1))
		Expect(remotePoliciesWithDescription(ctx, "mig-adopt")).To(HaveLen(1))

		By("pushing the v1 spec to the shared remote policy")
		Eventually(ruleActions(legacyID), timeout, interval).Should(ConsistOf("deny"))

		By("deleting the legacy object")
		Expect(k8sClient.Delete(ctx, legacy)).To(Succeed())
		Eventually(gone(ctx, legacy), timeout, interval).Should(BeTrue())
		Consistently(func() int { return len(remotePoliciesWithDescription(ctx, "mig-adopt")) }, 2*time.Second, interval).Should(Equal(1))
		Expect(idOf(ctx, v1)(Default)).To(Equal(legacyID))
	})

	It("hands the remote policy back to legacy when the v1 object is deleted", func(ctx SpecContext) {
		legacy := newLegacy("mig-handback", "mig-handback")
		Expect(k8sClient.Create(ctx, legacy)).To(Succeed())
		Eventually(idOf(ctx, legacy), timeout, interval).ShouldNot(BeEmpty())
		id := idOf(ctx, legacy)(Default)

		v1 := newV1("mig-handback", "mig-handback")
		Expect(k8sClient.Create(ctx, v1)).To(Succeed())
		Eventually(idOf(ctx, v1), timeout, interval).Should(Equal(id))
		Eventually(ruleActions(id), timeout, interval).Should(ConsistOf("deny"))

		Expect(k8sClient.Delete(ctx, v1)).To(Succeed())
		Eventually(gone(ctx, v1), timeout, interval).Should(BeTrue())

		By("the legacy object becoming the writer again and pushing its spec")
		Eventually(readyReason(ctx, legacy), timeout, interval).Should(Equal(ippolicy.ReasonIPPolicyActive))
		Eventually(ruleActions(id), timeout, interval).Should(ConsistOf("allow"))
		Expect(idOf(ctx, legacy)(Default)).To(Equal(id))
		Expect(remotePoliciesWithDescription(ctx, "mig-handback")).To(HaveLen(1))

		By("writing later edits to the legacy object")
		Eventually(func(g Gomega) {
			current := &ingressv1alpha1.IPPolicy{}
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(legacy), current)).To(Succeed())
			current.Spec.Rules = []ingressv1alpha1.IPPolicyRule{{CIDR: "10.0.0.0/8", Action: "deny"}}
			g.Expect(k8sClient.Update(ctx, current)).To(Succeed())
		}, timeout, interval).Should(Succeed())
		Eventually(ruleActions(id), timeout, interval).Should(ConsistOf("deny"))
		Expect(readyReason(ctx, legacy)(Default)).To(Equal(ippolicy.ReasonIPPolicyActive))
	})

	It("hands the remote policy back when the v1 object vanishes without a delete pass", func(ctx SpecContext) {
		legacy := newLegacy("mig-vanish", "mig-vanish")
		Expect(k8sClient.Create(ctx, legacy)).To(Succeed())
		Eventually(idOf(ctx, legacy), timeout, interval).ShouldNot(BeEmpty())
		id := idOf(ctx, legacy)(Default)

		v1 := newV1("mig-vanish", "mig-vanish")
		Expect(k8sClient.Create(ctx, v1)).To(Succeed())
		Eventually(idOf(ctx, v1), timeout, interval).Should(Equal(id))
		Eventually(readyReason(ctx, legacy), timeout, interval).Should(Equal(ippolicy.ReasonSupersededByV1))

		By("stripping the v1 finalizer by hand, then deleting it")
		Eventually(func(g Gomega) {
			current := &ngrokv1.IPPolicy{}
			g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(v1), current)).To(Succeed())
			current.SetFinalizers(nil)
			g.Expect(k8sClient.Update(ctx, current)).To(Succeed())
		}, timeout, interval).Should(Succeed())
		Expect(k8sClient.Delete(ctx, v1)).To(Succeed())
		Eventually(gone(ctx, v1), timeout, interval).Should(BeTrue())

		Eventually(readyReason(ctx, legacy), timeout, interval).Should(Equal(ippolicy.ReasonIPPolicyActive))
		Eventually(ruleActions(id), timeout, interval).Should(ConsistOf("allow"))
	})

	It("keeps the remote policy when v1 is applied and legacy deleted back to back", func(ctx SpecContext) {
		legacy := newLegacy("mig-race", "mig-race")
		// A legacy object from 0.25 still carries the finalizer that holds it
		// until v1 adopts its ID. This build no longer adds one, so without it
		// the delete could land before v1 reads the legacy ID.
		legacy.Finalizers = []string{util.FinalizerName}
		Expect(k8sClient.Create(ctx, legacy)).To(Succeed())
		Eventually(idOf(ctx, legacy), timeout, interval).ShouldNot(BeEmpty())
		id := idOf(ctx, legacy)(Default)

		v1 := newV1("mig-race", "mig-race")
		Expect(k8sClient.Create(ctx, v1)).To(Succeed())
		Expect(k8sClient.Delete(ctx, legacy)).To(Succeed())

		Eventually(gone(ctx, legacy), timeout, interval).Should(BeTrue())
		Eventually(idOf(ctx, v1), timeout, interval).Should(Equal(id))
		Expect(remotePoliciesWithDescription(ctx, "mig-race")).To(HaveLen(1))
	})

	It("deletes the shared remote policy once both objects are gone", func(ctx SpecContext) {
		legacy := newLegacy("mig-both-gone", "mig-both-gone")
		Expect(k8sClient.Create(ctx, legacy)).To(Succeed())
		Eventually(idOf(ctx, legacy), timeout, interval).ShouldNot(BeEmpty())
		id := idOf(ctx, legacy)(Default)

		v1 := newV1("mig-both-gone", "mig-both-gone")
		Expect(k8sClient.Create(ctx, v1)).To(Succeed())
		Eventually(idOf(ctx, v1), timeout, interval).Should(Equal(id))

		Expect(k8sClient.Delete(ctx, legacy)).To(Succeed())
		Eventually(gone(ctx, legacy), timeout, interval).Should(BeTrue())
		Expect(k8sClient.Delete(ctx, v1)).To(Succeed())
		Eventually(gone(ctx, v1), timeout, interval).Should(BeTrue())

		Eventually(func() int { return len(remotePoliciesWithDescription(ctx, "mig-both-gone")) }, timeout, interval).Should(BeZero())
	})
})

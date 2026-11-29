package server_test

import (
	"connectrpc.com/connect/v2"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("Mutation errors on the wire", Label(testsupport.DBLabel), func() {
	It("are aborted for a stale revision and already_exists for a reused key, each with its detail", func(ctx SpecContext) {
		url := pg.DatabaseURL(ctx)
		me := bootstrap(ctx, url, "unix", myUID)
		r := start(ctx, url, options{})
		c := r.socketClient()

		created, err := c.CreateArea(ctx, &horizonv1.CreateAreaRequest{IdempotencyKey: "k1", Mutation: &horizonv1.CreateAreaMutation{Name: "Writing"}})
		Expect(err).NotTo(HaveOccurred())
		area := created.GetResult().GetResources()[0].GetResource().GetArea()
		Expect(area.GetMeta().GetWriter().GetId()).To(Equal(me.PrincipalID), "the writer is the transport's principal")
		Eventually(r.log.String).Should(ContainSubstring(`"changeset":"` + created.GetResult().GetChangesetId() + `"`))

		_, err = c.UpdateArea(ctx, &horizonv1.UpdateAreaRequest{IdempotencyKey: "k2", Mutation: &horizonv1.UpdateAreaMutation{
			AreaId: area.GetId(), ExpectedRevision: 9, Patch: &horizonv1.AreaPatch{Name: "Stale"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"name"}}}})
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeAborted))
		d := detailOf(err)
		Expect(d.GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT))
		Expect(d.GetCurrentRevision()).To(Equal(int64(1)))

		_, err = c.CreateArea(ctx, &horizonv1.CreateAreaRequest{IdempotencyKey: "k1", Mutation: &horizonv1.CreateAreaMutation{Name: "Different"}})
		Expect(connect.CodeOf(err)).To(Equal(connect.CodeAlreadyExists))
		Expect(detailOf(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_IDEMPOTENCY_KEY_REUSED))
	})
})

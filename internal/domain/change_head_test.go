package domain_test

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The change head as of a time", Label(testsupport.DBLabel), func() {
	It("is the latest ChangeSet committed by then, 0 before any, and the head after the last", func(ctx SpecContext) {
		w := newWorld(ctx)
		before := time.Now().Add(-time.Hour)
		w.area(ctx, "First")
		w.area(ctx, "Second")
		listed, err := w.svc.ListChanges(ctx, &horizonv1.ListChangesRequest{PageSize: 10})
		Expect(err).NotTo(HaveOccurred())
		Expect(listed.GetChangesets()).To(HaveLen(2))
		first, second := listed.GetChangesets()[0], listed.GetChangesets()[1]

		at := func(t time.Time) int64 {
			GinkgoHelper()
			res, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{AsOf: timestamppb.New(t)})
			Expect(err).NotTo(HaveOccurred())
			return res.GetCursor()
		}
		Expect(at(before)).To(BeZero(), "nothing was committed an hour ago")
		Expect(at(first.GetCommittedAt().AsTime())).To(Equal(first.GetSequence()), "a ChangeSet committed exactly then counts")
		Expect(at(second.GetCommittedAt().AsTime().Add(-time.Microsecond))).To(Equal(first.GetSequence()))
		Expect(at(time.Now().Add(time.Hour))).To(Equal(second.GetSequence()), "a later time is the current head")

		By("and absent, it is the current head")
		now, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(now.GetCursor()).To(Equal(second.GetSequence()))
	})

	It("refuses a time that is not one, naming as_of", func(ctx SpecContext) {
		w := newWorld(ctx)
		_, err := w.svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{AsOf: &timestamppb.Timestamp{Nanos: -1}})
		Expect(detail(err).GetReason()).To(Equal(horizonv1.ErrorReason_ERROR_REASON_INVALID_FIELD))
		Expect(detail(err).GetFieldPath()).To(Equal("as_of"))
	})
})

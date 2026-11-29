package horizon_test

import (
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// iscPermission is the ISC license as https://opensource.org/license/isc
// gives it, after its copyright line.
const iscPermission = `Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that the above copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.`

var _ = Describe("The licence", func() {
	It("is the ISC license, word for word, under an ISC License heading", func() {
		raw, err := os.ReadFile("LICENSE.md")
		Expect(err).NotTo(HaveOccurred())

		heading, rest, found := strings.Cut(string(raw), "\n\n")
		Expect(found).To(BeTrue(), "LICENSE.md is a heading, a blank line, then the text")
		Expect(heading).To(Equal("# ISC License"))
		copyright, body, found := strings.Cut(rest, "\n\n")
		Expect(found).To(BeTrue(), "the copyright line, a blank line, then the permission notice")
		Expect(copyright).To(MatchRegexp(`^Copyright \d{4} \S.*$`))
		Expect(strings.TrimRight(body, " \t\r\n")).To(Equal(iscPermission))
	})

	It("is named and linked from the README", func() {
		raw, err := os.ReadFile("README.md")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring("[ISC license](LICENSE.md)"))
	})
})

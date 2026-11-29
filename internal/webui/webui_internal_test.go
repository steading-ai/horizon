package webui

import (
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Serving the built UI", func() {
	built := fstest.MapFS{
		"index.html":       {Data: []byte("<!doctype html><title>app</title>")},
		"assets/app-1.js":  {Data: []byte("console.log(1)")},
		"assets/app-1.css": {Data: []byte("body{}")},
	}
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		serve(built).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec
	}

	It("serves a file that exists, with its own type", func() {
		rec := get("/assets/app-1.js")
		Expect(rec.Code).To(Equal(http.StatusOK))
		Expect(rec.Header().Get("Content-Type")).To(ContainSubstring("javascript"))
	})

	It("answers any route the application handles with index.html", func() {
		for _, route := range []string{"/", "/roadmap", "/records/01JDW4Z9X8Y7W6V5T4S3R2Q1P0"} {
			rec := get(route)
			Expect(rec.Code).To(Equal(http.StatusOK), route)
			Expect(rec.Body.String()).To(ContainSubstring("<title>app</title>"), route)
		}
	})

	It("answers a missing file with a 404, never with index.html", func() {
		rec := get("/assets/app-0.js")
		Expect(rec.Code).To(Equal(http.StatusNotFound))
		Expect(rec.Body.String()).NotTo(ContainSubstring("<title>app</title>"))
	})
})

package bosh_test

import (
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	. "github.com/cloudfoundry/bosh-deployment-resource/bosh"
)

var _ = Describe("BoshIOClient", func() {
	var (
		server        *httptest.Server
		client        BoshIOClient
		requestedPath string
		statusCode    int
		body          string
		responseBody  []byte
		err           error
	)

	BeforeEach(func() {
		requestedPath = ""
		statusCode = http.StatusOK
		body = `[{"name":"bosh-google-kvm-ubuntu-noble"}]`

		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requestedPath = r.URL.Path
			w.WriteHeader(statusCode)
			_, _ = w.Write([]byte(body))
		}))
		client = BoshIOClient{APIURL: server.URL + "/api/v1/stemcells/%s"}
	})

	AfterEach(func() {
		server.Close()
	})

	JustBeforeEach(func() {
		responseBody, err = client.Stemcells("bosh-google-kvm-ubuntu-noble")
	})

	It("requests the stemcell by name", func() {
		Expect(err).ToNot(HaveOccurred())
		Expect(requestedPath).To(Equal("/api/v1/stemcells/bosh-google-kvm-ubuntu-noble"))
		Expect(responseBody).To(Equal([]byte(body)))
	})

	Context("when the stemcell is unknown", func() {
		BeforeEach(func() {
			statusCode = http.StatusNotFound
			body = ""
		})

		It("returns an empty list", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(responseBody).To(Equal([]byte("[]")))
		})
	})

	Context("when the stemcell API fails", func() {
		BeforeEach(func() {
			statusCode = http.StatusInternalServerError
			body = "boom"
		})

		It("returns an error", func() {
			Expect(err).To(MatchError(ContainSubstring("500")))
			Expect(responseBody).To(BeNil())
		})
	})
})

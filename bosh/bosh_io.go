package bosh

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const (
	boshIOAPIURL = "https://bosh.io/api/v1/stemcells/%s"
)

var (
	errStemcellVersionNotFound = errors.New("stemcell version not found")

	cpiStemcellMap = map[string]string{
		"google_cpi":     "google-kvm",
		"alicloud_cpi":   "alicloud-kvm",
		"vcloud_cpi":     "vcloud-esxi",
		"aws_cpi":        "aws-xen-hvm",
		"openstack_cpi":  "openstack-kvm",
		"virtualbox_cpi": "vsphere-esxi",
		"docker_cpi":     "warden-boshlite",
		"vsphere_cpi":    "vsphere-esxi",
		"azure_cpi":      "azure-hyperv",
		"warden_cpi":     "warden-boshlite",
	}
)

type BoshIOStemcell struct {
	Name    string
	Version string
	URL     string
	Sha1    string
}

//go:generate counterfeiter . BoshIO
type BoshIO interface {
	Stemcells(name string) ([]byte, error)
}

type BoshIOClient struct {
	// APIURL is the bosh.io stemcell API endpoint template. It defaults to
	// boshIOAPIURL when empty.
	APIURL string
}

func (c BoshIOClient) Stemcells(name string) ([]byte, error) {
	apiURL := c.APIURL
	if apiURL == "" {
		apiURL = boshIOAPIURL
	}

	resp, err := http.Get(fmt.Sprintf(apiURL, name))
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close() //nolint:errcheck

	// bosh.io reports unknown stemcell names as an empty list. Treat a 404 the
	// same way so fallback lookups keep working if the API ever starts
	// returning it instead.
	if resp.StatusCode == http.StatusNotFound {
		return []byte("[]"), nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected response from the stemcell API: %s", resp.Status)
	}

	return io.ReadAll(resp.Body)
}

func LookupBoshIOStemcell(c BoshIO, cpi, os, version string, light bool) (BoshIOStemcell, error) {
	if version == "latest" {
		return BoshIOStemcell{},
			errors.New("Auto upload of \"latest\" stemcell is not support, please use bosh-io-stemcell-resource") //nolint:staticcheck
	}
	names, err := stemcellNames(cpi, os)
	if err != nil {
		return BoshIOStemcell{}, err
	}

	for _, name := range names {
		stemcells, err := c.Stemcells(name)
		if err != nil {
			return BoshIOStemcell{}, err
		}

		stemcell, err := filterStemcells(stemcells, version, light)
		if errors.Is(err, errStemcellVersionNotFound) {
			continue
		}
		if err != nil {
			return BoshIOStemcell{}, err
		}

		return stemcell, nil
	}

	return BoshIOStemcell{}, fmt.Errorf("did not find a suitable stemcell with version: %s", version)
}

func filterStemcells(raw []byte, version string, light bool) (BoshIOStemcell, error) {
	var stemcells []struct {
		Name    string
		Version string
		Regular struct {
			URL  string
			Sha1 string
		}
		Light struct {
			URL  string
			Sha1 string
		}
	}

	err := json.Unmarshal(raw, &stemcells)
	if err != nil {
		return BoshIOStemcell{}, err
	}

	for _, s := range stemcells {
		if s.Version == version {
			out := BoshIOStemcell{
				Name:    s.Name,
				Version: s.Version,
			}
			if light {
				out.URL = s.Light.URL
				out.Sha1 = s.Light.Sha1
			} else {
				out.URL = s.Regular.URL
				out.Sha1 = s.Regular.Sha1
			}
			return out, nil
		}
	}
	return BoshIOStemcell{}, errStemcellVersionNotFound
}

// stemcellNames returns the bosh.io stemcell names to try for the given CPI and
// operating system. Stemcells for Ubuntu jammy and older carry a "-go_agent"
// suffix, while noble, resolute and later releases dropped it, so the suffixed
// name is tried first and the suffix-less name is used as a fallback. Lines
// without the suffix therefore cost one extra request.
func stemcellNames(cpi, os string) ([]string, error) {
	name, ok := cpiStemcellMap[cpi]
	if !ok {
		return nil, fmt.Errorf("Failed to determine stemcell name for cpi: %s", cpi) //nolint:staticcheck
	}
	stemcellName := fmt.Sprintf("bosh-%s-%s", name, os)
	return []string{stemcellName + "-go_agent", stemcellName}, nil
}

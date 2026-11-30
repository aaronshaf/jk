package jenkins

import (
	"strings"
	"testing"

	"github.com/aaronshaf/jk/internal/apperr"
)

func TestDecodeNodes(t *testing.T) {
	ok := `[{"id":"1","displayName":"a","result":"FAILURE","state":"FINISHED","startTime":null,"durationInMillis":12.0,"actions":[{"link":{"href":"/x"}},{}]},
	         {"id":"2","displayName":"b","result":null,"state":null,"actions":[]}]`
	nodes, err := DecodeNodes([]byte(ok))
	if err != nil || len(nodes) != 2 || nodes[0].Actions[0].Link.Href != "/x" || nodes[1].Result != nil || *nodes[0].DurationInMillis != 12 {
		t.Fatalf("nodes=%+v err=%v", nodes, err)
	}

	bad := map[string]string{
		"not json":      `nope`,
		"not array":     `{"id":"1"}`,
		"null":          `null`,
		"missing id":    `[{"displayName":"a","actions":[]}]`,
		"bad result":    `[{"id":"1","displayName":"a","result":"EXPLODED","actions":[]}]`,
		"bad state":     `[{"id":"1","displayName":"a","state":"WEIRD","actions":[]}]`,
		"wrong id type": `[{"id":1,"displayName":"a","actions":[]}]`,
	}
	for name, body := range bad {
		_, err := DecodeNodes([]byte(body))
		if err == nil || kindOf(err) != apperr.KindValidation || !strings.Contains(err.Error(), "Failed to validate Jenkins API response") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestDecodeRuns(t *testing.T) {
	ok := `[{"id":"3","result":null,"state":"RUNNING","_links":{"self":{"href":"/h"}},"changeSet":[{"commitId":"c","msg":"m"}],"causes":[{"shortDescription":"d"}]}]`
	runs, err := DecodeRuns([]byte(ok))
	if err != nil || runs[0].Links.Self.Href != "/h" || runs[0].ChangeSet[0].Msg != "m" || runs[0].Causes[0].ShortDescription != "d" {
		t.Fatalf("runs=%+v err=%v", runs, err)
	}
	if r, err := DecodeRuns([]byte(`[]`)); err != nil || len(r) != 0 {
		t.Errorf("empty runs: %v %v", r, err)
	}
	for name, body := range map[string]string{
		"missing id":   `[{"_links":{"self":{"href":"/h"}}}]`,
		"missing href": `[{"id":"1"}]`,
		"bad result":   `[{"id":"1","result":"NOPE","_links":{"self":{"href":"/h"}}}]`,
		"not array":    `{}`,
		"bad state":    `[{"id":"1","state":"NOPE","_links":{"self":{"href":"/h"}}}]`,
	} {
		if _, err := DecodeRuns([]byte(body)); kindOf(err) != apperr.KindValidation {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

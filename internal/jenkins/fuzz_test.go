package jenkins

import "testing"

func FuzzParseNodeURL(f *testing.F) {
	f.Add("https://jenkins.example.com/blue/organizations/jenkins/MyProject/detail/main/123/pipeline/45")
	f.Add("https://jenkins.example.com/blue/rest/organizations/jenkins/pipelines/A/runs/1/nodes/2/")
	f.Add("")
	f.Fuzz(func(t *testing.T, input string) {
		_, _, _ = ParseNodeURL(input)
	})
}

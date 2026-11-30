// Dumps the TypeScript locator behavior as a corpus the Go tests replay.
// Run: bun scripts/gen-locator-corpus.ts > testdata/locator_corpus.json
import { Effect, Exit } from "effect";
import { parseLocator, parseJobLocator, parseNodeUrl } from "../src/lib/jenkins/locator.ts";

const inputs = [
  "https://jenkins.example.com/job/MyProject/123/",
  "https://jenkins.example.com/job/MyProject/job/main/123/",
  "https://jenkins.example.com/job/MyProject/job/main/123",
  "https://jenkins.inst-ci.net/job/App%20Fundamentals/job/sentry-inst_jobs/43/",
  "https://jenkins.inst-ci.net/job/EDU%20Shared/job/gallery_transifreq/2297/console",
  "https://jenkins.example.com/job/a%2Fb/1/",
  "https://jenkins.example.com/job/%2e%2e/job/x/1/",
  "https://jenkins.example.com/job/..%2Fetc/1/",
  "https://jenkins.example.com/job/bad%ZZname/1/",
  "https://jenkins.example.com/job/semi;colon/1/",
  "https://jenkins.example.com/job/pipe%7Cname/1/",
  "https://jenkins.example.com/job/quote%27s/1/",
  "https://jenkins.example.com/job/ctrl%00name/1/",
  "https://jenkins.example.com/job/caf%C3%A9/1/",
  "https://jenkins.example.com/job/%FF/1/",
  "https://jenkins.example.com/job/%20/1/",
  "https://jenkins.example.com/job/feature%2Ffoo/job/x/9/",
  "https://jenkins.example.com/job/Canvas/job/feature/job/my%20branch/99/",
  "https://jenkins.example.com/blue/organizations/jenkins/pipelines/MyProject/runs/123",
  "https://jenkins.example.com/blue/rest/organizations/jenkins/pipelines/MyProject/pipelines/test-suites/pipelines/JS/runs/55/",
  "https://jenkins.example.com/blue/organizations/jenkins/pipelines/App%20Fundamentals/runs/7",
  "pipelines/MyProject/123",
  "pipelines/MyProject/main/123",
  "pipelines/MyProject/main/runs/123",
  "pipelines/My Project/main/123",
  "pipelines/My%20Project/main/123",
  "pipelines/../etc/123",
  "pipelines/My;Project/123",
  "pipelines/MyProject/",
  "pipelines/MyProject",
  "pipelines//MyProject/1",
  "123",
  "",
  "invalid-locator",
  "https://jenkins.example.com/job/MyProject/",
  "https://jenkins.example.com/job/MyProject/job/main/",
  "https://jenkins.example.com/job/MyProject/job/main",
  "https://jenkins.example.com/job/App%20Fundamentals/job/x/",
  "https://jenkins.example.com/blue/organizations/jenkins/pipelines/MyProject/",
  "https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534",
  "https://jenkins.example.com/blue/organizations/jenkins/pipelines/EDU%20Shared/pipelines/g/detail/g/12/pipeline/34",
  "https://jenkins.example.com/blue/organizations/jenkins/pipelines/a%2Fb/detail/b/1/pipeline/2",
];

const run = (f: (s: string) => any, s: string) => {
  const exit = Effect.runSyncExit(f(s));
  return Exit.isSuccess(exit) ? { ok: true, value: exit.value } : { ok: false };
};

const out = inputs.map((input) => ({
  input,
  build: run(parseLocator, input),
  job: run(parseJobLocator, input),
  node: run(parseNodeUrl, input),
}));
console.log(JSON.stringify(out, null, 2));

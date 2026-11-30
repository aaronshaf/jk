import { Effect } from "effect";
import { InvalidLocatorError } from "../effects/errors.ts";
import type { PipelineInfo, JobInfo } from "./schemas.ts";

/**
 * Parse various Jenkins locator formats into pipeline path and build number
 *
 * Supported formats:
 * 1. Full Jenkins URL with /job/: https://jenkins.example.com/job/MyProject/job/main/123/
 * 2. Full Jenkins URL with /pipelines/: https://jenkins.example.com/blue/.../pipelines/MyProject/main/runs/123
 * 3. Pipeline path with build: pipelines/MyProject/main/123
 * 4. Pipeline path with /runs/: pipelines/MyProject/main/runs/123
 */

// Regex patterns for different locator formats
const JOB_URL_REGEX = /\/job\/([^/]+(?:\/job\/[^/]+)*)\/(\d+)/;
const PIPELINE_URL_REGEX = /\/pipelines\/([^/]+(?:\/[^/]+)*)\/runs\/(\d+)/;
const PIPELINE_PATH_REGEX = /^pipelines\/([^/]+(?:\/[^/]+)*)\/(\d+)$/;
const PIPELINE_PATH_WITH_RUNS_REGEX =
  /^pipelines\/([^/]+(?:\/[^/]+)*)\/runs\/(\d+)$/;

// Blue Ocean node URL format: .../pipelines/Path/detail/BranchName/BuildNumber/pipeline/NodeId
const PIPELINE_NODE_URL_REGEX = /\/pipelines\/([^/]+(?:\/[^/]+)*)\/detail\/[^/]+\/(\d+)\/pipeline\/(\d+)/;

// Job locator patterns (no build number)
const JOB_URL_NO_BUILD_REGEX = /\/job\/([^/]+(?:\/job\/[^/]+)*)\/?$/;
const JOB_PIPELINE_URL_REGEX = /\/pipelines\/([^/]+(?:\/[^/]+)*)\/?$/;
const JOB_PATH_REGEX = /^pipelines\/([^/]+(?:\/[^/]+)*)\/?$/;

// Segments are validated after URL-decoding. Jenkins allows spaces and most punctuation in job
// names; path separators, traversal, shell metacharacters and control characters are rejected.
// eslint-disable-next-line no-control-regex
const UNSAFE_SEGMENT_REGEX = /[\\/\u0000-\u001f\u007f?#;&|$`<>"']/;

const decodeSegment = (segment: string): string | null => {
  try {
    return decodeURIComponent(segment);
  } catch {
    return null;
  }
};

/**
 * Decode and validate a pipeline path. Returns the decoded path, or null if
 * any segment is unsafe (path traversal, separators, control characters).
 */
const normalizePipelinePath = (path: string): string | null => {
  const segments = path.split("/").filter((seg) => seg.length > 0);
  if (segments.length === 0) return null;

  const decoded: string[] = [];
  for (const segment of segments) {
    const value = decodeSegment(segment);
    if (value === null || value.trim().length === 0) return null;
    if (value === "." || value === "..") return null;
    if (UNSAFE_SEGMENT_REGEX.test(value)) return null;
    decoded.push(value);
  }
  return decoded.join("/");
};

const INVALID_PATH_MESSAGE =
  "Pipeline path contains invalid characters. Path separators, shell metacharacters, control characters and '.'/'..' segments are not allowed.";

/** URL-encode each segment of a decoded pipeline path for use in request URLs. */
const encodePipelinePath = (path: string): string =>
  path.split("/").map(encodeURIComponent).join("/");

type PathExtractor = (match: RegExpMatchArray) => string;

// Convert /job/Foo/job/Bar to Foo/Bar
const fromJobUrl: PathExtractor = (m) => m[1].replace(/\/job\//g, "/");
// Drop the /pipelines/ prefixes of the Blue Ocean path: "A/pipelines/B" -> "A/B"
const fromPipelineUrl: PathExtractor = (m) => m[1].replace(/\/pipelines\//g, "/");
const fromPlainPath: PathExtractor = (m) => m[1];

const toSafePath = (
  rawPath: string,
  locator: string
): Effect.Effect<string, InvalidLocatorError> => {
  const safePath = normalizePipelinePath(`pipelines/${rawPath}`);
  return safePath === null
    ? Effect.fail(new InvalidLocatorError({ message: INVALID_PATH_MESSAGE, locator }))
    : Effect.succeed(safePath);
};

const JOB_LOCATOR_FORMATS: ReadonlyArray<[RegExp, PathExtractor]> = [
  [JOB_URL_REGEX, fromJobUrl],
  [PIPELINE_URL_REGEX, fromPipelineUrl],
  [PIPELINE_PATH_WITH_RUNS_REGEX, fromPlainPath],
  [PIPELINE_PATH_REGEX, fromPlainPath],
];

const JOB_ONLY_LOCATOR_FORMATS: ReadonlyArray<[RegExp, PathExtractor]> = [
  [JOB_URL_NO_BUILD_REGEX, fromJobUrl],
  [JOB_PIPELINE_URL_REGEX, fromPipelineUrl],
  [JOB_PATH_REGEX, fromPlainPath],
];

/**
 * Parse a locator string into pipeline info
 */
export const parseLocator = (
  locator: string
): Effect.Effect<PipelineInfo, InvalidLocatorError> => {
  for (const [regex, extract] of JOB_LOCATOR_FORMATS) {
    const match = locator.match(regex);
    if (match) {
      const buildNumber = parseInt(match[2], 10);
      return Effect.map(toSafePath(extract(match), locator), (path) => ({
        path,
        buildNumber,
      }));
    }
  }

  return Effect.fail(
    new InvalidLocatorError({
      message: `Invalid locator format. Expected one of:
  - Jenkins URL: https://jenkins.example.com/job/MyProject/123/
  - Pipeline URL: https://jenkins.example.com/.../pipelines/MyProject/runs/123
  - Pipeline path: pipelines/MyProject/123
  - Pipeline path with runs: pipelines/MyProject/runs/123`,
      locator,
    })
  );
};

/**
 * Parse a job locator string into job info (no build number)
 */
export const parseJobLocator = (
  locator: string
): Effect.Effect<JobInfo, InvalidLocatorError> => {
  for (const [regex, extract] of JOB_ONLY_LOCATOR_FORMATS) {
    const match = locator.match(regex);
    if (match) {
      return Effect.map(toSafePath(extract(match), locator), (path) => ({ path }));
    }
  }

  return Effect.fail(
    new InvalidLocatorError({
      message: `Invalid job locator format. Expected one of:
  - Jenkins job URL: https://jenkins.example.com/job/MyProject/
  - Pipeline URL: https://jenkins.example.com/.../pipelines/MyProject/
  - Pipeline path: pipelines/MyProject`,
      locator,
    })
  );
};

/**
 * Build the Blue Ocean API path to replay a whole build
 */
export const buildReplayPath = (info: PipelineInfo): string =>
  `/blue/rest/organizations/jenkins/${encodePipelinePath(info.path)}/runs/${info.buildNumber}/replay/`;

/**
 * Build the classic Jenkins API path to restart from a specific stage
 * Only works on Declarative Pipelines.
 */
export const buildClassicRestartStagePath = (
  info: PipelineInfo,
  stageName: string
): string => {
  const classicPath = info.path
    .replace(/^pipelines\//, "")
    .split("/")
    .map((seg) => `job/${encodeURIComponent(seg)}`)
    .join("/");
  return `/${classicPath}/${info.buildNumber}/restart/restartPipeline?stageName=${encodeURIComponent(stageName)}`;
};

/**
 * Build the classic Jenkins API path to stop a build
 */
export const buildClassicStopPath = (info: PipelineInfo): string => {
  const classicPath = info.path
    .replace(/^pipelines\//, "")
    .split("/")
    .map((seg) => `job/${encodeURIComponent(seg)}`)
    .join("/");
  return `/${classicPath}/${info.buildNumber}/stop`;
};

/**
 * Build the Blue Ocean API path for runs list
 */
export const buildRunsApiPath = (jobInfo: JobInfo, limit: number): string => {
  return `/blue/rest/organizations/jenkins/${encodePipelinePath(jobInfo.path)}/runs/?limit=${limit}`;
};

/**
 * Build the Blue Ocean API path for build nodes
 */
export const buildNodesApiPath = (pipelineInfo: PipelineInfo): string => {
  return `/blue/rest/organizations/jenkins/${encodePipelinePath(pipelineInfo.path)}/runs/${pipelineInfo.buildNumber}/nodes/`;
};

/**
 * Build the Blue Ocean API path for node console output
 */
export const buildNodeConsoleApiPath = (
  pipelineInfo: PipelineInfo,
  nodeId: string
): string => {
  return `/blue/rest/organizations/jenkins/${encodePipelinePath(pipelineInfo.path)}/runs/${pipelineInfo.buildNumber}/nodes/${nodeId}/log/`;
};

/**
 * Build a human-readable URL for a build
 */
export const buildWebUrl = (
  jenkinsBaseUrl: string,
  pipelineInfo: PipelineInfo
): string => {
  const baseUrl = jenkinsBaseUrl.replace(/\/$/, "");
  return `${baseUrl}/blue/organizations/jenkins/${encodePipelinePath(pipelineInfo.path)}/detail/${encodeURIComponent(pipelineInfo.path.split("/").pop() ?? "")}/${pipelineInfo.buildNumber}/`;
};

/**
 * Build a human-readable URL for a specific node
 */
export const buildNodeWebUrl = (
  jenkinsBaseUrl: string,
  pipelineInfo: PipelineInfo,
  nodeId: string
): string => {
  return `${buildWebUrl(jenkinsBaseUrl, pipelineInfo)}pipeline/${nodeId}`;
};

/**
 * Parse a Blue Ocean node URL to extract pipeline info and node ID
 * Example: https://jenkins.example.com/blue/.../pipelines/MyProject/main/detail/main/154928/pipeline/534
 * Returns: { pipelineInfo: { path: "pipelines/MyProject/main", buildNumber: 154928 }, nodeId: "534" }
 */
export const parseNodeUrl = (
  url: string
): Effect.Effect<
  { pipelineInfo: PipelineInfo; nodeId: string },
  InvalidLocatorError
> => {
  const nodeMatch = url.match(PIPELINE_NODE_URL_REGEX);
  if (!nodeMatch) {
    return Effect.fail(
      new InvalidLocatorError({
        message: `Invalid node URL format. Expected Blue Ocean pipeline node URL like:
  https://jenkins.example.com/blue/.../pipelines/Project/Branch/detail/Branch/BuildNumber/pipeline/NodeId`,
        locator: url,
      })
    );
  }

  const buildNumber = parseInt(nodeMatch[2], 10);
  const nodeId = nodeMatch[3];

  return Effect.map(
    toSafePath(fromPipelineUrl(nodeMatch), url),
    (path) => ({ pipelineInfo: { path, buildNumber }, nodeId })
  );
};

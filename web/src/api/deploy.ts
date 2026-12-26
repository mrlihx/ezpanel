import { request } from './client';

export type DeployTarget = {
  type: 'website' | 'compose';
  id: string;
  name: string;
  path: string;
};

export type DeployPipeline = {
  id: string;
  name: string;
  targetType: 'website' | 'compose';
  targetId: string;
  targetName: string;
  targetPath: string;
  repoUrl: string;
  branch: string;
  authType: 'none' | 'token' | 'ssh_key';
  hasSecret: boolean;
  outputDir: string;
  buildCommand: string;
  keepReleases: number;
  enabled: boolean;
  alertOnFailure: boolean;
  alertChannelIds: string[];
  currentReleaseId: string;
  lastStatus: string;
  lastDeployAt?: string;
  webhookUrl: string;
  webhookToken?: string;
  createdAt: string;
  updatedAt: string;
};

export type DeployPipelineInput = {
  name: string;
  targetType: 'website' | 'compose';
  targetId: string;
  repoUrl: string;
  branch: string;
  authType: 'none' | 'token' | 'ssh_key';
  secret?: string;
  outputDir?: string;
  buildCommand?: string;
  keepReleases: number;
  enabled: boolean;
  alertOnFailure: boolean;
  alertChannelIds?: string[];
};

export type DeployRelease = {
  id: string;
  pipelineId: string;
  taskId: string;
  trigger: 'manual' | 'webhook' | 'rollback';
  branch: string;
  commitSha: string;
  commitMessage: string;
  status: 'running' | 'success' | 'failed';
  durationMs: number;
  errorMsg: string;
  createdAt: string;
};

export const listDeployTargets = () =>
  request<{ list: DeployTarget[] }>('/api/deploy/targets');

export const listDeployPipelines = () =>
  request<{ list: DeployPipeline[] }>('/api/deploy/pipelines');

export const saveDeployPipeline = (
  id: string | undefined,
  data: DeployPipelineInput,
) =>
  request<DeployPipeline>(
    id ? `/api/deploy/pipelines/${id}` : '/api/deploy/pipelines',
    { method: id ? 'PUT' : 'POST', data },
  );

export const deleteDeployPipeline = (id: string) =>
  request(`/api/deploy/pipelines/${id}`, { method: 'DELETE' });

export const rotateDeployToken = (id: string) =>
  request<DeployPipeline>(`/api/deploy/pipelines/${id}/rotate-token`, {
    method: 'POST',
  });

export const triggerDeploy = (id: string) =>
  request<{ taskId: string; releaseId: string }>(
    `/api/deploy/pipelines/${id}/trigger`,
    { method: 'POST' },
  );

export const listDeployReleases = (id: string) =>
  request<{ list: DeployRelease[] }>(`/api/deploy/pipelines/${id}/releases`);

export const rollbackDeployRelease = (id: string, releaseId: string) =>
  request<{ taskId: string; releaseId: string }>(
    `/api/deploy/pipelines/${id}/releases/${releaseId}/rollback`,
    { method: 'POST' },
  );

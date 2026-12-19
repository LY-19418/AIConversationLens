import { apiRequest } from './client';
import type { HealthReadyData } from './types';

/** A-02 在根路径，不在 /api/v1 之下。 */
export async function fetchHealthReady(signal?: AbortSignal): Promise<HealthReadyData> {
  return apiRequest<HealthReadyData>('/health/ready', { auth: false, prefix: '', signal });
}

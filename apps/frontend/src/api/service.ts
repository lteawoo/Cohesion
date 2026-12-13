import { apiFetch } from './client';

export interface ServiceStatus {
  manager: string;
  registration: string;
  runtime: string;
  autoStart: string;
  recovery: string;
  capabilities: string[];
}

export async function requestService(action: 'status' | 'restart' | 'autostart', enabled?: boolean): Promise<ServiceStatus> {
  const response = await apiFetch('/api/system/service' + (action === 'status' ? '' : '/' + action), {
    method: action === 'status' ? 'GET' : action === 'restart' ? 'POST' : 'PUT',
    ...(action === 'autostart' && {
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled }),
    }),
  });
  if (!response.ok) throw new Error(String(response.status));
  return response.json();
}

export type Role = "manager" | "owner" | "worker";
export type User = { id: string; email: string; name: string; role: Role };
export type Property = { id: string; name: string; accessInstructions: string };
export type Job = {
  id: string;
  title: string;
  propertyId: string;
  propertyName: string;
  accessInstructions: string;
  workerName: string;
  schedule?: JobSchedule;
  checklist?: ChecklistVersion & PropertyChecklistSettingsForJob;
};

export type JobSchedule = {
  accessStart: string;
  accessEnd: string;
} & ({ scheduledAt: string; dueAt?: never; guestArrivalAt?: never } | {
  dueAt: string; scheduledAt?: never; guestArrivalAt: string; leadMinutes: number;
});
export type ChecklistStep = { title: string; instructions: string };
export type ChecklistVersion = {
  id: string; templateId: string; title: string; serviceType: string; version: number; steps: ChecklistStep[];
};
export type PropertyChecklistSettings = { instructions: string; problemSpots: string[] };
type PropertyChecklistSettingsForJob = { propertyInstructions: string; problemSpots: string[] };
export type PropertyWorker = { id: string; name: string };

export const workspaceName: Record<Role, string> = {
  manager: "Manager workspace",
  owner: "Owner workspace",
  worker: "Worker workspace",
};

export class APIError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export async function api<T>(
  path: string,
  { method = "GET", body, signal }: { method?: string; body?: unknown; signal?: AbortSignal } = {},
): Promise<T> {
  let response: Response;
  try {
    response = await fetch("/api/v1" + path, {
      method,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
  } catch (error) {
    if (signal?.aborted) throw error;
    throw new Error("Could not reach Reve. Check your connection and try again.");
  }
  if (!response.ok) {
    const result = await response.json().catch(() => null);
    throw new APIError(result?.error ?? "Could not load this page. Try again.", response.status);
  }
  if (response.status === 204) return undefined as T;
  return response.json();
}

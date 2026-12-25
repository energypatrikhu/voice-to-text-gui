import { writable } from "svelte/store";

export type UpdateState = "idle" | "checking" | "available" | "up-to-date" | "downloading" | "ready" | "error";

export interface UpdateStatus {
  state: UpdateState;
  version: string;
  error: string;
  written: number;
  total: number;
}

export const updateStatus = writable<UpdateStatus>({
  state: "idle",
  version: "",
  error: "",
  written: 0,
  total: 0,
});

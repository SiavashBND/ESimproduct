import { ApiError } from "@/api/client";
import { errorText } from "./fa";

/** Field-level errors from a 422 answer, plus a general message for everything else. */
export function formErrors(e: unknown): { fields: Record<string, string>; message: string } {
  if (e instanceof ApiError) {
    return { fields: e.details ?? {}, message: e.details && Object.keys(e.details).length ? errorText(e.code) : errorText(e.code, e.message) };
  }
  return { fields: {}, message: "ارتباط با سرور برقرار نشد." };
}

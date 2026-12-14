import { half } from "./oxc_declares_dep";

export function quarter(n: number): number {
  return half(half(n));
}

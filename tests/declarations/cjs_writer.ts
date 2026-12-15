/** The emit needs tsgo's whole program; the declaration is still oxc's. */
export function labelFor(value: string): string {
  return `label:${value}`;
}

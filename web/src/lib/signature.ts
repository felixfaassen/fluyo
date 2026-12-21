/** The fields a signature template may hold, each as {field}. */
export const signatureFields = ["name", "role", "phone", "email", "booking"] as const;

/**
 * The signature as the server renders it (mail.Signature): each field filled in, a line with an
 * empty field left out whole, blank lines at the start and end gone. Used for the live previews.
 */
export function renderSignature(template: string, fields: Record<string, string>): string {
  return template
    .replace(/\r\n/g, "\n")
    .split("\n")
    .flatMap((line) => {
      let empty = false;
      const out = line.replace(/\{(name|role|phone|email|booking)\}/g, (_, k: string) => {
        const v = (fields[k] ?? "").replace(/\n/g, " ").trim();
        if (!v) empty = true;
        return v;
      });
      return empty ? [] : [out.trimEnd()];
    })
    .join("\n")
    .replace(/^\n+|\n+$/g, "");
}

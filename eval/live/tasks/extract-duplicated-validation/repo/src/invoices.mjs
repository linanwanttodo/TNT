export function createInvoice(lines) {
  if (!Array.isArray(lines) || lines.length === 0) {
    throw new Error("invoice needs at least one line");
  }
  for (const line of lines) {
    if (!line || typeof line !== "object") {
      throw new Error("line must be an object");
    }
    if (typeof line.sku !== "string" || line.sku.trim() === "") {
      throw new Error("sku is required");
    }
    if (!Number.isInteger(line.quantity) || line.quantity <= 0) {
      throw new Error("quantity must be a positive integer");
    }
    if (typeof line.unitCents !== "number" || line.unitCents < 0) {
      throw new Error("unitCents must be a non-negative number");
    }
  }
  const totalCents = lines.reduce(
    (sum, line) => sum + line.unitCents * line.quantity,
    0,
  );
  return { lines: lines.map((line) => ({ ...line })), totalCents };
}

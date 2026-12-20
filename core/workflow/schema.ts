/**
 * Minimal JSON Schema subset validator for `agent(prompt, { schema })`.
 *
 * Supported keywords: `type` (single or array; string / number / integer /
 * boolean / object / array / null), `enum`, `const`, `required`,
 * `properties`, `additionalProperties` (boolean or schema), `items`
 * (single schema applied to every element), `minimum`, `maximum`,
 * `minLength`, `minItems`, `maxItems`. Unknown keywords are ignored so
 * scripts can carry richer schemas for the host / model without breaking
 * validation. A boolean schema is honoured (`true` accepts, `false`
 * rejects).
 */

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function typeOf(value: unknown): string {
  if (value === null) {
    return "null";
  }
  if (Array.isArray(value)) {
    return "array";
  }
  if (typeof value === "number" && Number.isInteger(value)) {
    return "integer";
  }
  return typeof value;
}

function matchesType(value: unknown, type: string): boolean {
  const actual = typeOf(value);
  if (type === "number") {
    return actual === "number" || actual === "integer";
  }
  return actual === type;
}

function deepEqual(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) {
    return true;
  }
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((v, i) => deepEqual(v, b[i]));
  }
  if (isPlainObject(a) && isPlainObject(b)) {
    const aKeys = Object.keys(a);
    return (
      aKeys.length === Object.keys(b).length &&
      aKeys.every((k) => k in b && deepEqual(a[k], b[k]))
    );
  }
  return false;
}

function validateConstAndEnum(
  value: unknown,
  schema: Record<string, unknown>,
  path: string,
  errors: string[],
): void {
  if ("const" in schema && !deepEqual(value, schema.const)) {
    errors.push(`${path}: expected const ${JSON.stringify(schema.const)}`);
  }
  if (Array.isArray(schema.enum)) {
    if (!schema.enum.some((candidate) => deepEqual(value, candidate))) {
      errors.push(
        `${path}: expected one of ${JSON.stringify(schema.enum)}, got ${JSON.stringify(value)}`,
      );
    }
  }
}

/** Returns false when the value's type does not match the schema. */
function validateType(
  value: unknown,
  schema: Record<string, unknown>,
  path: string,
  errors: string[],
): boolean {
  if (typeof schema.type !== "string" && !Array.isArray(schema.type)) {
    return true;
  }
  const types = (
    Array.isArray(schema.type) ? schema.type : [schema.type]
  ).filter((t): t is string => typeof t === "string");
  if (types.length === 0 || types.some((t) => matchesType(value, t))) {
    return true;
  }
  errors.push(
    `${path}: expected type ${types.join(" | ")}, got ${typeOf(value)}`,
  );
  return false;
}

function validateNumericBounds(
  value: unknown,
  schema: Record<string, unknown>,
  path: string,
  errors: string[],
): void {
  if (typeof value !== "number") {
    return;
  }
  if (typeof schema.minimum === "number" && value < schema.minimum) {
    errors.push(`${path}: ${value} < minimum ${schema.minimum}`);
  }
  if (typeof schema.maximum === "number" && value > schema.maximum) {
    errors.push(`${path}: ${value} > maximum ${schema.maximum}`);
  }
}

function validateStringLength(
  value: unknown,
  schema: Record<string, unknown>,
  path: string,
  errors: string[],
): void {
  if (
    typeof value === "string" &&
    typeof schema.minLength === "number" &&
    value.length < schema.minLength
  ) {
    errors.push(`${path}: string shorter than minLength ${schema.minLength}`);
  }
}

function validateArrayItems(
  value: unknown,
  schema: Record<string, unknown>,
  path: string,
  errors: string[],
): void {
  if (!Array.isArray(value)) {
    return;
  }
  if (typeof schema.minItems === "number" && value.length < schema.minItems) {
    errors.push(`${path}: fewer than minItems ${schema.minItems}`);
  }
  if (typeof schema.maxItems === "number" && value.length > schema.maxItems) {
    errors.push(`${path}: more than maxItems ${schema.maxItems}`);
  }
  if (schema.items !== undefined) {
    value.forEach((item, i) => {
      errors.push(
        ...validateAgainstSchema(item, schema.items, `${path}[${i}]`),
      );
    });
  }
}

function validateAdditionalProperties(
  value: Record<string, unknown>,
  schema: Record<string, unknown>,
  properties: Record<string, unknown>,
  path: string,
  errors: string[],
): void {
  if (schema.additionalProperties === false) {
    for (const key of Object.keys(value)) {
      if (!Object.prototype.hasOwnProperty.call(properties, key)) {
        errors.push(`${path}: additional property "${key}" not allowed`);
      }
    }
    return;
  }
  if (isPlainObject(schema.additionalProperties)) {
    for (const key of Object.keys(value)) {
      if (!Object.prototype.hasOwnProperty.call(properties, key)) {
        errors.push(
          ...validateAgainstSchema(
            value[key],
            schema.additionalProperties,
            `${path}.${key}`,
          ),
        );
      }
    }
  }
}

function validateObjectProperties(
  value: unknown,
  schema: Record<string, unknown>,
  path: string,
  errors: string[],
): void {
  if (!isPlainObject(value)) {
    return;
  }
  const properties = isPlainObject(schema.properties) ? schema.properties : {};
  if (Array.isArray(schema.required)) {
    for (const key of schema.required) {
      if (
        typeof key === "string" &&
        !Object.prototype.hasOwnProperty.call(value, key)
      ) {
        errors.push(`${path}: missing required property "${key}"`);
      }
    }
  }
  for (const [key, propSchema] of Object.entries(properties)) {
    if (Object.prototype.hasOwnProperty.call(value, key)) {
      errors.push(
        ...validateAgainstSchema(value[key], propSchema, `${path}.${key}`),
      );
    }
  }
  validateAdditionalProperties(value, schema, properties, path, errors);
}

/**
 * Validate `value` against `schema`; returns human-readable error strings
 * with JSON-path-ish locations. An empty array means valid.
 */
export function validateAgainstSchema(
  value: unknown,
  schema: unknown,
  path = "$",
): string[] {
  if (schema === true || schema === undefined) {
    return [];
  }
  if (schema === false) {
    return [`${path}: value not allowed`];
  }
  if (!isPlainObject(schema)) {
    return [`${path}: invalid schema (expected object)`];
  }

  const errors: string[] = [];
  validateConstAndEnum(value, schema, path, errors);
  if (!validateType(value, schema, path, errors)) {
    // Further keyword checks would only add noise on a type mismatch.
    return errors;
  }
  validateNumericBounds(value, schema, path, errors);
  validateStringLength(value, schema, path, errors);
  validateArrayItems(value, schema, path, errors);
  validateObjectProperties(value, schema, path, errors);
  return errors;
}

/**
 * Best-effort extraction of a JSON value from agent text: the whole text,
 * a fenced ```json block, or the first balanced object/array substring.
 * Returns `{ ok: false }` when nothing parses.
 */
export function extractJsonFromText(
  text: string,
): { ok: true; value: unknown } | { ok: false } {
  const trimmed = text.trim();
  try {
    return { ok: true, value: JSON.parse(trimmed) };
  } catch {
    // fall through to extraction
  }

  const fenced = trimmed.match(/```(?:json)?\s*\n([\s\S]*?)```/);
  if (fenced) {
    try {
      return { ok: true, value: JSON.parse(fenced[1].trim()) };
    } catch {
      // fall through
    }
  }

  for (let start = 0; start < trimmed.length; start++) {
    const open = trimmed[start];
    if (open !== "{" && open !== "[") {
      continue;
    }
    const close = open === "{" ? "}" : "]";
    let depth = 0;
    let inString = false;
    let escaped = false;
    for (let i = start; i < trimmed.length; i++) {
      const ch = trimmed[i];
      if (inString) {
        if (escaped) {
          escaped = false;
        } else if (ch === "\\") {
          escaped = true;
        } else if (ch === '"') {
          inString = false;
        }
        continue;
      }
      if (ch === '"') {
        inString = true;
      } else if (ch === open) {
        depth++;
      } else if (ch === close) {
        depth--;
        if (depth === 0) {
          try {
            return {
              ok: true,
              value: JSON.parse(trimmed.slice(start, i + 1)),
            };
          } catch {
            break;
          }
        }
      }
    }
  }
  return { ok: false };
}

import { Input } from "@knowcel/ui";
import { useId } from "react";

/** The part of a JSON Schema property this form understands. */
interface Property {
  type?: string;
  title?: string;
  description?: string;
  enum?: (string | number)[];
  default?: unknown;
  writeOnly?: boolean;
  format?: string;
  minimum?: number;
  maximum?: number;
}

export interface SettingField extends Property {
  name: string;
  required: boolean;
}

type Schema = { properties?: Record<string, Property>; required?: string[] } | undefined;

/** The settings a service's schema describes, in the order it lists them. */
export function schemaFields(schema: Schema): SettingField[] {
  const required = new Set(schema?.required ?? []);
  return Object.entries(schema?.properties ?? {}).map(([name, p]) => ({
    ...p,
    name,
    required: required.has(name),
  }));
}

/** Form state per setting: text as typed, booleans as such. */
export type SettingValues = Record<string, string | boolean>;

/** The values a form starts with: an instance's stored settings (never its secrets) or the defaults. */
export function initialValues(
  fields: SettingField[],
  stored?: Record<string, unknown>,
): SettingValues {
  const values: SettingValues = {};
  for (const f of fields) {
    if (f.writeOnly) {
      values[f.name] = "";
      continue;
    }
    const v = stored?.[f.name] ?? f.default;
    if (f.type === "boolean") values[f.name] = v === true;
    else values[f.name] = v === undefined || v === null ? "" : String(v);
  }
  return values;
}

/**
 * The settings to send: typed values, without empty optional ones. A secret left empty is
 * omitted, which keeps the stored value.
 */
export function toSettings(
  fields: SettingField[],
  values: SettingValues,
): Record<string, string | number | boolean> {
  const out: Record<string, string | number | boolean> = {};
  for (const f of fields) {
    const v = values[f.name];
    if (f.type === "boolean") {
      out[f.name] = v === true;
    } else if (typeof v === "string" && v.trim() !== "") {
      const n = Number(v);
      out[f.name] = f.type === "integer" || f.type === "number" ? (Number.isNaN(n) ? v : n) : v;
    }
  }
  return out;
}

/**
 * The inputs for a service's settings, generated from its JSON Schema. A property marked
 * writeOnly is a secret: it is a password field that is never filled in, and an instance that
 * has a stored value says so.
 */
export function SettingsFields({
  fields,
  values,
  onChange,
  errors,
  storedSecrets = [],
}: {
  fields: SettingField[];
  values: SettingValues;
  onChange: (name: string, value: string | boolean) => void;
  /** Problems per setting, shown next to the field. */
  errors: Record<string, string>;
  /** The names of the secrets that already have a value. */
  storedSecrets?: string[];
}) {
  const id = useId();
  return (
    <>
      {fields.map((f) => {
        const fid = `${id}-${f.name}`;
        const hint = `${fid}-hint`;
        const err = `${fid}-err`;
        const label = f.title || f.name;
        const error = errors[f.name];
        const secretSet = f.writeOnly && storedSecrets.includes(f.name);
        const describedBy = [f.description || secretSet ? hint : "", error ? err : ""]
          .filter(Boolean)
          .join(" ");
        const common = {
          id: fid,
          "aria-describedby": describedBy || undefined,
          "aria-invalid": error ? true : undefined,
        };
        if (f.type === "boolean") {
          return (
            <div key={f.name}>
              <label className="flex items-start gap-2 text-sm">
                <input
                  type="checkbox"
                  className="mt-0.5 size-4 accent-accent"
                  {...common}
                  checked={values[f.name] === true}
                  onChange={(e) => onChange(f.name, e.target.checked)}
                />
                <span>
                  {label}
                  {f.description && (
                    <span id={hint} className="block text-xs text-fg-muted">
                      {f.description}
                    </span>
                  )}
                </span>
              </label>
              {error && (
                <p id={err} className="mt-1 text-xs text-danger">
                  {error}
                </p>
              )}
            </div>
          );
        }
        return (
          <div key={f.name}>
            <label htmlFor={fid} className="block text-sm font-medium">
              {label}
              {f.required && !secretSet && <span className="text-fg-muted"> (required)</span>}
            </label>
            {(f.description || secretSet) && (
              <p id={hint} className="mt-0.5 text-xs text-fg-muted">
                {f.description}
                {secretSet && " A value is stored; leave this empty to keep it."}
              </p>
            )}
            {f.enum ? (
              <select
                {...common}
                className="mt-1 w-full rounded-control border border-border-strong bg-surface px-3 py-1.5 text-sm hover:border-fg-muted"
                value={String(values[f.name] ?? "")}
                onChange={(e) => onChange(f.name, e.target.value)}
              >
                {!f.required && <option value="">Not set</option>}
                {f.enum.map((o) => (
                  <option key={String(o)} value={String(o)}>
                    {String(o)}
                  </option>
                ))}
              </select>
            ) : (
              <Input
                {...common}
                className="mt-1"
                type={
                  f.writeOnly
                    ? "password"
                    : f.type === "integer" || f.type === "number"
                      ? "number"
                      : f.format === "uri"
                        ? "url"
                        : "text"
                }
                min={f.minimum}
                max={f.maximum}
                autoComplete={f.writeOnly ? "new-password" : "off"}
                value={String(values[f.name] ?? "")}
                onChange={(e) => onChange(f.name, e.target.value)}
              />
            )}
            {error && (
              <p id={err} className="mt-1 text-xs text-danger">
                {error}
              </p>
            )}
          </div>
        );
      })}
    </>
  );
}

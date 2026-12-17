import {
  type ConnectorInstance,
  type ConnectorService,
  ConnectorServiceStatus,
  IngestionService,
} from "@knowcel/ingestion-api/knowcel/ingestion/v1/ingestion_pb";
import { toast, useClient, useMutation, useQuery, useQueryClient } from "@knowcel/module-sdk";
import {
  type AccessChoice,
  AccessPicker,
  Badge,
  Button,
  brandText,
  Card,
  CheckCircle2,
  CircleAlert,
  ConfirmDialog,
  DelayedLoading,
  Dialog,
  EmptyState,
  ErrorMessage,
  fieldViolations,
  Input,
  isValidAccess,
  Plug,
  Plus,
  SkeletonRows,
} from "@knowcel/ui";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { formError, registryError } from "./registry.ts";
import { SERVICES_REFRESH_MS, useConnectorServices } from "./Services.tsx";
import {
  initialValues,
  SettingsFields,
  type SettingValues,
  schemaFields,
  toSettings,
} from "./SettingsFields.tsx";
import { useMyTeams } from "./useMyTeams.ts";

export const INSTANCES_KEY = ["connector-instances"];
const DEFAULT_INTERVAL = 3600;
const MIN_INTERVAL = 60;

/** The configured connectors, with the form to add, change and test them. */
export function Instances() {
  const client = useClient(IngestionService);
  const queryClient = useQueryClient();
  const services = useConnectorServices();
  const { teams } = useMyTeams();
  const instances = useQuery({
    queryKey: INSTANCES_KEY,
    queryFn: () => client.listConnectorInstances({}),
    refetchInterval: SERVICES_REFRESH_MS,
  });
  const [editing, setEditing] = useState<ConnectorInstance | "new" | null>(null);
  const [deleting, setDeleting] = useState<ConnectorInstance | null>(null);
  const list = useRef<HTMLDivElement>(null);

  const approved = (services.data?.services ?? []).filter(
    (s) => s.status === ConnectorServiceStatus.APPROVED,
  );
  const serviceName = (id: string) => services.data?.services.find((s) => s.id === id)?.name ?? "";
  const teamName = (id: string) => teams.find((t) => t.id === id)?.name ?? "another team";
  const remove = useMutation({
    mutationFn: (i: ConnectorInstance) => client.deleteConnectorInstance({ id: i.id }),
    onSuccess: async (_, i) => {
      setDeleting(null);
      toast.success(`${i.name} deleted`);
      await queryClient.invalidateQueries({ queryKey: INSTANCES_KEY });
    },
  });

  const rows = instances.data?.instances ?? [];
  return (
    <section aria-labelledby="instances-heading" className="flex min-w-0 flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="instances-heading" className="text-xl">
          Configured connectors
        </h2>
        <Button disabled={approved.length === 0} onClick={() => setEditing("new")}>
          <span className="inline-flex items-center gap-1">
            <Plus className="size-4" aria-hidden="true" />
            Add connector
          </span>
        </Button>
      </div>
      {instances.isPending ? (
        <Card>
          <DelayedLoading>
            <SkeletonRows label="Loading configured connectors" />
          </DelayedLoading>
        </Card>
      ) : instances.error && !instances.data ? (
        <div className="flex flex-col items-start gap-3">
          <ErrorMessage error={registryError(instances.error)} />
          <Button variant="secondary" onClick={() => instances.refetch()}>
            Try again
          </Button>
        </div>
      ) : (
        <>
          {instances.error && (
            <div className="flex flex-col items-start gap-3">
              <ErrorMessage error={registryError(instances.error)} />
              <p className="text-sm text-fg-muted">The list below may be out of date.</p>
              <Button variant="secondary" onClick={() => instances.refetch()}>
                Try again
              </Button>
            </div>
          )}
          {rows.length === 0 ? (
            <Card>
              <EmptyState icon={Plug}>
                {approved.length === 0
                  ? "No connectors yet. Approve a service above first; then you can add a connector that uses it."
                  : "No connectors yet. Add one to sync a system into documents or search it while people chat."}
              </EmptyState>
            </Card>
          ) : (
            <div ref={list} tabIndex={-1} className="outline-none">
              <Card>
                <ul aria-label="Configured connectors" className="divide-y divide-border">
                  {rows.map((i) => (
                    <li key={i.id} className="flex flex-wrap items-start justify-between gap-3 p-4">
                      <div className="min-w-0 flex-1 basis-60">
                        <h3 className="font-sans text-base font-medium wrap-anywhere">{i.name}</h3>
                        <p className="mt-1 text-xs text-fg-muted wrap-anywhere">
                          {serviceName(i.serviceId) || "Unknown service"}
                          {" · "}
                          {i.public
                            ? "Everyone can read it"
                            : `Teams: ${i.teamIds.map(teamName).join(", ")}`}
                        </p>
                        <div className="mt-2 flex flex-wrap gap-1">
                          {i.sync && <Badge tone="info">Syncs every {interval(i)}</Badge>}
                          {i.liveSearch && <Badge tone="info">Live search</Badge>}
                        </div>
                      </div>
                      <div className="flex flex-wrap gap-2">
                        <Button
                          variant="secondary"
                          aria-label={`Edit ${i.name}`}
                          onClick={() => setEditing(i)}
                        >
                          Edit
                        </Button>
                        <Button
                          variant="secondary"
                          aria-label={`Delete ${i.name}`}
                          onClick={() => setDeleting(i)}
                        >
                          Delete
                        </Button>
                      </div>
                    </li>
                  ))}
                </ul>
              </Card>
            </div>
          )}
        </>
      )}
      <InstanceDialog
        target={editing}
        services={approved}
        onClose={() => setEditing(null)}
        onSaved={() => queryClient.invalidateQueries({ queryKey: INSTANCES_KEY })}
      />
      <ConfirmDialog
        open={deleting !== null}
        title={`Delete ${deleting?.name ?? "connector"}?`}
        confirmLabel="Delete connector"
        pending={remove.isPending}
        error={registryError(remove.error)?.message}
        onConfirm={() => deleting && remove.mutate(deleting)}
        onCancel={() => {
          remove.reset();
          setDeleting(null);
        }}
        fallbackFocus={list}
      >
        {brandText(
          "Knowcelium stops syncing and searching it. Documents it already synced stay available.",
        )}
      </ConfirmDialog>
    </section>
  );
}

/** "1 hour", "30 minutes": the sync interval of an instance. */
function interval(i: ConnectorInstance): string {
  const s = i.intervalSeconds || DEFAULT_INTERVAL;
  if (s % 3600 === 0) return s === 3600 ? "hour" : `${s / 3600} hours`;
  if (s % 60 === 0) return s === 60 ? "minute" : `${s / 60} minutes`;
  return `${s} seconds`;
}

interface Draft {
  name: string;
  serviceId: string;
  values: SettingValues;
  access: AccessChoice;
  sync: boolean;
  interval: string;
  live: boolean;
}

function serviceDefaults(s: ConnectorService | undefined) {
  const caps = s?.capabilities ?? [];
  return {
    values: initialValues(schemaFields(s?.settingsSchema)),
    sync: caps.includes("sync"),
    live: !caps.includes("sync") && caps.includes("search"),
  };
}

function blankDraft(services: ConnectorService[]): Draft {
  const s = services[0];
  return {
    name: "",
    serviceId: s?.id ?? "",
    access: { team: false, teamIds: [] },
    interval: String(DEFAULT_INTERVAL),
    ...serviceDefaults(s),
  };
}

function draftOf(i: ConnectorInstance, services: ConnectorService[]): Draft {
  const s = services.find((x) => x.id === i.serviceId);
  return {
    name: i.name,
    serviceId: i.serviceId,
    values: initialValues(schemaFields(s?.settingsSchema), i.settings),
    access: { team: !i.public, teamIds: i.teamIds },
    sync: i.sync,
    interval: String(i.intervalSeconds || DEFAULT_INTERVAL),
    live: i.liveSearch,
  };
}

/** Field violations of a rejected save as messages next to their fields. */
function violationMap(err: unknown, prefix: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const v of fieldViolations(err)) {
    if (v.field.startsWith(prefix)) out[v.field.slice(prefix.length)] ??= v.description;
  }
  return out;
}

function InstanceDialog({
  target,
  services,
  onClose,
  onSaved,
}: {
  target: ConnectorInstance | "new" | null;
  services: ConnectorService[];
  onClose: () => void;
  onSaved: () => unknown;
}) {
  const client = useClient(IngestionService);
  const { teams } = useMyTeams();
  const form = useId();
  const open = target !== null;
  const editing = target !== null && target !== "new" ? target : null;
  const [draft, setDraft] = useState<Draft>(() => blankDraft(services));
  const [problems, setProblems] = useState<Record<string, string>>({});
  const nameRef = useRef<HTMLInputElement>(null);

  // Each opening starts from the instance being edited, or from a blank form.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only opening resets the form; a refreshed service list must not discard what was typed
  useEffect(() => {
    if (target === null) return;
    setDraft(target === "new" ? blankDraft(services) : draftOf(target, services));
    setProblems({});
    test.reset();
    save.reset();
  }, [target]);

  const service = services.find((s) => s.id === draft.serviceId);
  const fields = useMemo(() => schemaFields(service?.settingsSchema), [service]);
  const caps = service?.capabilities ?? [];
  const patch = (p: Partial<Draft>) => setDraft((d) => ({ ...d, ...p }));

  const spec = () => ({
    name: draft.name.trim(),
    public: !draft.access.team,
    teamIds: draft.access.team ? draft.access.teamIds : [],
    sync: draft.sync,
    liveSearch: draft.live,
    intervalSeconds: draft.sync ? Number(draft.interval) || 0 : 0,
    settings: toSettings(fields, draft.values),
  });

  const save = useMutation({
    mutationFn: async () => {
      const res = editing
        ? await client.updateConnectorInstance({ id: editing.id, spec: spec() })
        : await client.createConnectorInstance({ serviceId: draft.serviceId, spec: spec() });
      return res.instance;
    },
    onSuccess: async (instance) => {
      toast.success(`${instance?.name ?? "Connector"} saved`);
      await onSaved();
      onClose();
    },
  });
  const test = useMutation({
    mutationFn: () =>
      client.testConnectorInstance({
        serviceId: editing ? "" : draft.serviceId,
        instanceId: editing?.id ?? "",
        settings: toSettings(fields, draft.values),
      }),
  });

  const server = violationMap(save.error, "spec.");
  const handled = new Set(
    [
      "spec.name",
      "spec.sync",
      "spec.live_search",
      "spec.interval_seconds",
      "spec.team_ids",
      ...fields.map((f) => `spec.settings.${f.name}`),
    ].filter((f) => fieldViolations(save.error).some((v) => v.field === f)),
  );
  const settingErrors: Record<string, string> = { ...problems };
  for (const [k, v] of Object.entries(server)) {
    if (k.startsWith("settings.")) settingErrors[k.slice("settings.".length)] ??= v;
  }
  const testProblems = test.data?.problems ?? [];
  for (const p of testProblems) if (p.setting) settingErrors[p.setting] ??= p.message;
  const nameError = problems.name ?? server.name;
  const accessError = server.team_ids;
  const kindError = problems.kind ?? server.sync ?? server.live_search;
  const intervalError = problems.interval ?? server.interval_seconds;

  const validate = (): boolean => {
    const p: Record<string, string> = {};
    if (draft.name.trim() === "") p.name = "Give the connector a name";
    if (!draft.sync && !draft.live) p.kind = "Turn on sync, live search or both";
    if (draft.sync && !(Number(draft.interval) >= MIN_INTERVAL)) {
      p.interval = `Sync at most once a minute: at least ${MIN_INTERVAL} seconds`;
    }
    if (!isValidAccess(draft.access)) p.access = "Choose at least one team";
    const stored = editing?.secretKeys ?? [];
    for (const f of fields) {
      const v = draft.values[f.name];
      const empty = typeof v === "string" && v.trim() === "";
      if (
        f.required &&
        f.type !== "boolean" &&
        empty &&
        !(f.writeOnly && stored.includes(f.name))
      ) {
        p[f.name] = `${f.title || f.name} is required`;
      }
    }
    setProblems(p);
    if (p.name) nameRef.current?.focus();
    return Object.keys(p).length === 0;
  };

  const knownTeams = teams.map((t) => ({ id: t.id, name: t.name }));
  const unknownTeams = draft.access.teamIds
    .filter((id) => !teams.some((t) => t.id === id))
    .map((id) => ({ id, name: "Another team", disabled: false }));

  return (
    <Dialog
      open={open}
      onClose={() => {
        save.reset();
        onClose();
      }}
      title={editing ? `Edit ${editing.name}` : "Add connector"}
      footer={
        <>
          <Button variant="secondary" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          <Button type="submit" form={form} disabled={save.isPending}>
            {save.isPending ? "Saving…" : "Save connector"}
          </Button>
        </>
      }
    >
      {open && (
        <form
          id={form}
          noValidate
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (validate()) save.mutate();
          }}
        >
          <div>
            <label htmlFor={`${form}-name`} className="block text-sm font-medium">
              Name
            </label>
            <Input
              id={`${form}-name`}
              ref={nameRef}
              className="mt-1"
              maxLength={64}
              value={draft.name}
              aria-invalid={nameError ? true : undefined}
              aria-describedby={nameError ? `${form}-name-err` : undefined}
              onChange={(e) => patch({ name: e.target.value })}
            />
            {nameError && (
              <p id={`${form}-name-err`} className="mt-1 text-xs text-danger">
                {nameError}
              </p>
            )}
          </div>

          <div>
            <label htmlFor={`${form}-service`} className="block text-sm font-medium">
              Service
            </label>
            <select
              id={`${form}-service`}
              disabled={editing !== null}
              className="mt-1 w-full rounded-control border border-border-strong bg-surface px-3 py-1.5 text-sm hover:border-fg-muted disabled:opacity-60"
              value={draft.serviceId}
              onChange={(e) => {
                const s = services.find((x) => x.id === e.target.value);
                patch({ serviceId: e.target.value, ...serviceDefaults(s) });
                setProblems({});
                test.reset();
              }}
            >
              {editing && !service && <option value={editing.serviceId}>Unknown service</option>}
              {services.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name || s.url}
                </option>
              ))}
            </select>
          </div>

          <SettingsFields
            fields={fields}
            values={draft.values}
            storedSecrets={editing?.secretKeys}
            errors={settingErrors}
            onChange={(name, value) => {
              patch({ values: { ...draft.values, [name]: value } });
              test.reset();
            }}
          />

          <div className="flex flex-col items-start gap-2">
            <Button
              variant="secondary"
              disabled={test.isPending || !service}
              onClick={() => test.mutate()}
            >
              {test.isPending ? "Testing…" : "Test connection"}
            </Button>
            <div role="status" className="text-sm">
              {test.data?.ok && (
                <p className="inline-flex items-center gap-1 text-success">
                  <CheckCircle2 className="size-4" aria-hidden="true" />
                  The service accepts these settings.
                </p>
              )}
              {test.data && !test.data.ok && (
                <div className="text-danger">
                  <p className="inline-flex items-center gap-1">
                    <CircleAlert className="size-4" aria-hidden="true" />
                    The test failed.
                  </p>
                  {testProblems.some((p) => !p.setting) && (
                    <ul className="list-disc pl-5">
                      {testProblems
                        .filter((p) => !p.setting)
                        .map((p) => (
                          <li key={p.message}>{p.message}</li>
                        ))}
                    </ul>
                  )}
                </div>
              )}
            </div>
            {test.error && <ErrorMessage error={formError(test.error)} />}
          </div>

          <div>
            <AccessPicker
              legend="Who can read it"
              teams={[...knownTeams, ...unknownTeams]}
              value={draft.access}
              onChange={(access) => patch({ access })}
            />
            {(problems.access || accessError) && (
              <p className="mt-1 text-xs text-danger">{problems.access ?? accessError}</p>
            )}
          </div>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">What it does</legend>
            <label className="flex items-start gap-2 text-sm">
              <input
                type="checkbox"
                className="mt-0.5 size-4 accent-accent"
                checked={draft.sync}
                disabled={!caps.includes("sync")}
                onChange={(e) => patch({ sync: e.target.checked })}
              />
              <span>
                Sync into documents
                <span className="block text-xs text-fg-muted">
                  {caps.includes("sync")
                    ? "Copies its content into documents on a schedule."
                    : "This service cannot sync."}
                </span>
              </span>
            </label>
            {draft.sync && (
              <div className="ml-6">
                <label htmlFor={`${form}-interval`} className="block text-sm font-medium">
                  Seconds between syncs
                </label>
                <Input
                  id={`${form}-interval`}
                  className="mt-1 max-w-40"
                  type="number"
                  min={MIN_INTERVAL}
                  value={draft.interval}
                  aria-invalid={intervalError ? true : undefined}
                  aria-describedby={intervalError ? `${form}-interval-err` : undefined}
                  onChange={(e) => patch({ interval: e.target.value })}
                />
                {intervalError && (
                  <p id={`${form}-interval-err`} className="mt-1 text-xs text-danger">
                    {intervalError}
                  </p>
                )}
              </div>
            )}
            <label className="flex items-start gap-2 text-sm">
              <input
                type="checkbox"
                className="mt-0.5 size-4 accent-accent"
                checked={draft.live}
                disabled={!caps.includes("search")}
                onChange={(e) => patch({ live: e.target.checked })}
              />
              <span>
                Live search
                <span className="block text-xs text-fg-muted">
                  {caps.includes("search")
                    ? "Asks the service whenever someone chats. Everyone who may read this connector sees what a live search returns."
                    : "This service cannot search live."}
                </span>
              </span>
            </label>
            {kindError && <p className="text-xs text-danger">{kindError}</p>}
          </fieldset>

          <ErrorMessage error={formError(save.error)} exclude={[...handled]} />
        </form>
      )}
    </Dialog>
  );
}

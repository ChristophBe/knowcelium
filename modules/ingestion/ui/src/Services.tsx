import {
  type ConnectorService,
  IngestionService,
} from "@knowcel/ingestion-api/knowcel/ingestion/v1/ingestion_pb";
import { toast, useClient, useMutation, useQuery, useQueryClient } from "@knowcel/module-sdk";
import {
  Badge,
  Button,
  brandText,
  Card,
  Check,
  ConfirmDialog,
  Copy,
  DelayedLoading,
  Dialog,
  EmptyState,
  ErrorMessage,
  fieldError,
  Input,
  Plug,
  Plus,
  RelativeTime,
  SkeletonRows,
} from "@knowcel/ui";
import { useId, useRef, useState } from "react";
import { CONNECTOR_GUIDE_URL } from "./links.ts";
import { formError, registryError, serviceState, serviceStateText } from "./registry.ts";

/** How often the services refresh: heartbeats arrive every 30 s. */
export const SERVICES_REFRESH_MS = 30_000;

export const SERVICES_KEY = ["connector-services"];

/** The services of the registry, shared by the services and the instances sections. */
export function useConnectorServices() {
  const client = useClient(IngestionService);
  return useQuery({
    queryKey: SERVICES_KEY,
    queryFn: () => client.listConnectorServices({}),
    refetchInterval: SERVICES_REFRESH_MS,
  });
}

const VALIDITY = [
  { seconds: 3600, label: "1 hour" },
  { seconds: 86_400, label: "24 hours" },
  { seconds: 604_800, label: "7 days" },
];

/** The registered and added services, with what an admin does with them. */
export function Services() {
  const client = useClient(IngestionService);
  const queryClient = useQueryClient();
  const services = useConnectorServices();
  const [tokenOpen, setTokenOpen] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [removing, setRemoving] = useState<ConnectorService | null>(null);
  // A service at an http address is approved only after the admin accepted what that means.
  const [httpApproval, setHttpApproval] = useState<ConnectorService | null>(null);
  const list = useRef<HTMLDivElement>(null);

  const refresh = () => queryClient.invalidateQueries({ queryKey: SERVICES_KEY });
  const decide = useMutation({
    mutationFn: async (v: { service: ConnectorService; approve: boolean; allowHttp?: boolean }) => {
      if (v.approve) {
        await client.approveConnectorService({ id: v.service.id, allowHttp: v.allowHttp ?? false });
      } else await client.rejectConnectorService({ id: v.service.id });
    },
    onSuccess: async (_, { service, approve }) => {
      setHttpApproval(null);
      toast.success(approve ? `${service.name} approved` : `${service.name} rejected`);
      await refresh();
    },
  });
  const remove = useMutation({
    mutationFn: (s: ConnectorService) => client.removeConnectorService({ id: s.id }),
    onSuccess: async (_, s) => {
      setRemoving(null);
      toast.success(`${s.name} removed`);
      await Promise.all([
        refresh(),
        queryClient.invalidateQueries({ queryKey: ["connector-instances"] }),
      ]);
    },
  });

  const rows = services.data?.services ?? [];
  return (
    <section aria-labelledby="services-heading" className="flex min-w-0 flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="services-heading" className="text-xl">
          Services
        </h2>
        <div className="flex flex-wrap gap-2">
          <Button variant="secondary" onClick={() => setTokenOpen(true)}>
            Create registration token
          </Button>
          <Button onClick={() => setAddOpen(true)}>
            <span className="inline-flex items-center gap-1">
              <Plus className="size-4" aria-hidden="true" />
              Add service by URL
            </span>
          </Button>
        </div>
      </div>

      {services.isPending ? (
        <Card>
          <DelayedLoading>
            <SkeletonRows label="Loading services" />
          </DelayedLoading>
        </Card>
      ) : services.error && !services.data ? (
        <div className="flex flex-col items-start gap-3">
          <ErrorMessage error={registryError(services.error)} />
          <Button variant="secondary" onClick={() => services.refetch()}>
            Try again
          </Button>
        </div>
      ) : (
        <>
          {services.error && (
            <div className="flex flex-col items-start gap-3">
              <ErrorMessage error={registryError(services.error)} />
              <p className="text-sm text-fg-muted">The list below may be out of date.</p>
              <Button variant="secondary" onClick={() => services.refetch()}>
                Try again
              </Button>
            </div>
          )}
          <ErrorMessage error={formError(decide.error)} />
          {rows.length === 0 ? (
            <Card>
              <EmptyState
                icon={Plug}
                action={
                  <a
                    href={CONNECTOR_GUIDE_URL}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-sm font-medium text-accent underline"
                  >
                    Read the connector guide (opens in a new tab)
                  </a>
                }
              >
                No services yet. Create a registration token and give it to a connector service,
                which then registers itself and waits here for your approval, or add a service by
                its URL.
              </EmptyState>
            </Card>
          ) : (
            <div ref={list} tabIndex={-1} className="outline-none">
              <Card>
                <ul aria-label="Connector services" className="divide-y divide-border">
                  {rows.map((s) => (
                    <ServiceRow
                      key={s.id}
                      service={s}
                      busy={decide.isPending}
                      onDecide={(approve) =>
                        approve && s.url.startsWith("http://")
                          ? setHttpApproval(s)
                          : decide.mutate({ service: s, approve })
                      }
                      onRemove={() => setRemoving(s)}
                    />
                  ))}
                </ul>
              </Card>
            </div>
          )}
        </>
      )}

      <TokenDialog open={tokenOpen} onClose={() => setTokenOpen(false)} />
      <AddServiceDialog open={addOpen} onClose={() => setAddOpen(false)} onAdded={refresh} />
      <ConfirmDialog
        open={httpApproval !== null}
        title={`Approve ${httpApproval?.name ?? "service"} over http?`}
        confirmLabel="Approve over http"
        pending={decide.isPending}
        error={registryError(decide.error)?.message}
        onConfirm={() =>
          httpApproval && decide.mutate({ service: httpApproval, approve: true, allowHttp: true })
        }
        onCancel={() => {
          decide.reset();
          setHttpApproval(null);
        }}
        fallbackFocus={list}
      >
        {brandText(
          "This service is at an http address, so the settings and secrets Knowcelium sends to it are not encrypted. Approve it only on a trusted network.",
        )}
      </ConfirmDialog>
      <ConfirmDialog
        open={removing !== null}
        title={`Remove ${removing?.name ?? "service"}?`}
        confirmLabel="Remove service"
        pending={remove.isPending}
        error={registryError(remove.error)?.message}
        onConfirm={() => removing && remove.mutate(removing)}
        onCancel={() => {
          remove.reset();
          setRemoving(null);
        }}
        fallbackFocus={list}
      >
        {brandText(
          "Knowcelium forgets this service and deletes all of its connectors. Documents they synced stay. A registered service can register again with a new token.",
        )}
      </ConfirmDialog>
    </section>
  );
}

function ServiceRow({
  service: s,
  busy,
  onDecide,
  onRemove,
}: {
  service: ConnectorService;
  busy: boolean;
  onDecide: (approve: boolean) => void;
  onRemove: () => void;
}) {
  const state = serviceState(s);
  const { label, tone } = serviceStateText[state];
  return (
    <li className="flex flex-wrap items-start justify-between gap-3 p-4">
      <div className="min-w-0 flex-1 basis-60">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="font-sans text-base font-medium wrap-anywhere">{s.name || s.url}</h3>
          <Badge tone={tone}>{label}</Badge>
        </div>
        <p className="mt-1 font-mono text-xs wrap-anywhere text-fg-muted">{s.url}</p>
        <p className="mt-1 text-xs text-fg-muted">
          {s.kind && <span className="font-mono">{s.kind}</span>}
          {s.version && ` · version ${s.version}`}
          {" · "}
          {s.registered ? "Registered itself" : "Added by URL"}
          {s.capabilities.length > 0 && ` · ${s.capabilities.join(", ")}`}
        </p>
        <p className="mt-1 text-xs text-fg-muted">
          {s.lastSeenTime ? (
            <>
              Last seen <RelativeTime time={s.lastSeenTime} />
            </>
          ) : (
            "Not seen yet"
          )}
        </p>
        {s.description && <p className="mt-1 text-sm wrap-anywhere">{s.description}</p>}
      </div>
      <div className="flex flex-wrap gap-2">
        {state === "pending" && (
          <>
            <Button disabled={busy} aria-label={`Approve ${s.name}`} onClick={() => onDecide(true)}>
              Approve
            </Button>
            <Button
              variant="secondary"
              disabled={busy}
              aria-label={`Reject ${s.name}`}
              onClick={() => onDecide(false)}
            >
              Reject
            </Button>
          </>
        )}
        <Button variant="secondary" aria-label={`Remove ${s.name}`} onClick={onRemove}>
          Remove
        </Button>
      </div>
    </li>
  );
}

function TokenDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const client = useClient(IngestionService);
  const form = useId();
  const [label, setLabel] = useState("");
  const [ttl, setTtl] = useState(86_400);
  const [copied, setCopied] = useState(false);
  const create = useMutation({
    mutationFn: () => client.createRegistrationToken({ label: label.trim(), ttlSeconds: ttl }),
  });
  const close = () => {
    create.reset();
    setLabel("");
    setCopied(false);
    onClose();
  };
  const token = create.data?.token;
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(token ?? "");
      setCopied(true);
    } catch {
      toast.error("The token could not be copied. Select it and copy it by hand.");
    }
  };
  return (
    <Dialog
      open={open}
      onClose={close}
      title="Create registration token"
      footer={
        token ? (
          <Button onClick={close}>Done</Button>
        ) : (
          <>
            <Button variant="secondary" onClick={close} disabled={create.isPending}>
              Cancel
            </Button>
            <Button type="submit" form={form} disabled={create.isPending}>
              Create token
            </Button>
          </>
        )
      }
    >
      {token ? (
        <div className="flex flex-col gap-3">
          <p>
            Copy the token now: it is shown only once. Give it to the connector service as{" "}
            <code className="font-mono">KNOWCEL_REGISTRATION_TOKEN</code>. It is valid until{" "}
            <time>
              {create.data?.expireTime
                ? new Date(Number(create.data.expireTime.seconds) * 1000).toLocaleString()
                : ""}
            </time>{" "}
            and works once.
          </p>
          <label htmlFor={`${form}-token`} className="text-sm font-medium">
            Registration token
          </label>
          <div className="flex flex-wrap gap-2">
            <Input
              id={`${form}-token`}
              readOnly
              value={token}
              className="min-w-0 flex-1 basis-48 font-mono"
              onFocus={(e) => e.currentTarget.select()}
            />
            <Button variant="secondary" onClick={copy}>
              <span className="inline-flex items-center gap-1">
                {copied ? (
                  <Check className="size-4" aria-hidden="true" />
                ) : (
                  <Copy className="size-4" aria-hidden="true" />
                )}
                {copied ? "Copied" : "Copy token"}
              </span>
            </Button>
          </div>
        </div>
      ) : (
        <form
          id={form}
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate();
          }}
        >
          <div>
            <label htmlFor={`${form}-label`} className="block text-sm font-medium">
              Label
            </label>
            <p className="mt-0.5 text-xs text-fg-muted">
              What the token is for, for example the name of the service. It shows in logs.
            </p>
            <Input
              id={`${form}-label`}
              className="mt-1"
              value={label}
              maxLength={100}
              onChange={(e) => setLabel(e.target.value)}
            />
          </div>
          <div>
            <label htmlFor={`${form}-ttl`} className="block text-sm font-medium">
              Valid for
            </label>
            <select
              id={`${form}-ttl`}
              className="mt-1 w-full rounded-control border border-border-strong bg-surface px-3 py-1.5 text-sm hover:border-fg-muted"
              value={ttl}
              onChange={(e) => setTtl(Number(e.target.value))}
            >
              {VALIDITY.map((v) => (
                <option key={v.seconds} value={v.seconds}>
                  {v.label}
                </option>
              ))}
            </select>
          </div>
          <ErrorMessage error={registryError(create.error)} />
        </form>
      )}
    </Dialog>
  );
}

function AddServiceDialog({
  open,
  onClose,
  onAdded,
}: {
  open: boolean;
  onClose: () => void;
  onAdded: () => unknown;
}) {
  const client = useClient(IngestionService);
  const form = useId();
  const [url, setUrl] = useState("");
  const [secret, setSecret] = useState("");
  const [allowHttp, setAllowHttp] = useState(false);
  const add = useMutation({
    mutationFn: () => client.addConnectorService({ url: url.trim(), secret, allowHttp }),
    onSuccess: async (res) => {
      toast.success(`${res.service?.name || "Service"} added`);
      await onAdded();
      close();
    },
  });
  const close = () => {
    add.reset();
    setUrl("");
    setSecret("");
    setAllowHttp(false);
    onClose();
  };
  const urlError = fieldError(add.error, "url");
  const firstField = useRef<HTMLInputElement>(null);
  return (
    <Dialog
      open={open}
      onClose={close}
      title="Add service by URL"
      footer={
        <>
          <Button variant="secondary" onClick={close} disabled={add.isPending}>
            Cancel
          </Button>
          <Button type="submit" form={form} disabled={add.isPending}>
            {add.isPending ? "Adding…" : "Add service"}
          </Button>
        </>
      }
    >
      <form
        id={form}
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (url.trim() === "") {
            firstField.current?.focus();
            return;
          }
          add.mutate();
        }}
      >
        <p className="text-fg-muted">
          {brandText("Knowcelium asks the service for its description and approves it right away.")}
        </p>
        <div>
          <label htmlFor={`${form}-url`} className="block text-sm font-medium">
            Service URL
          </label>
          <Input
            id={`${form}-url`}
            ref={firstField}
            className="mt-1"
            type="url"
            required
            placeholder="https://connector.example.com"
            value={url}
            aria-invalid={urlError ? true : undefined}
            aria-describedby={urlError ? `${form}-url-err` : undefined}
            onChange={(e) => setUrl(e.target.value)}
          />
          {urlError && (
            <p id={`${form}-url-err`} className="mt-1 text-xs text-danger">
              {urlError}
            </p>
          )}
        </div>
        <div>
          <label htmlFor={`${form}-secret`} className="block text-sm font-medium">
            Secret
          </label>
          <p className="mt-0.5 text-xs text-fg-muted">
            The bearer secret the service expects, if it checks one. It is stored encrypted and
            never shown again.
          </p>
          <Input
            id={`${form}-secret`}
            className="mt-1"
            type="password"
            autoComplete="new-password"
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
          />
        </div>
        <label className="flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            className="mt-0.5 size-4 accent-accent"
            checked={allowHttp}
            onChange={(e) => setAllowHttp(e.target.checked)}
          />
          <span>
            Allow http
            <span className="block text-xs text-fg-muted">
              Settings and secrets are then sent unencrypted. Use it only on a trusted network.
            </span>
          </span>
        </label>
        <ErrorMessage error={formError(add.error)} exclude={["url"]} />
      </form>
    </Dialog>
  );
}

import { Code, ConnectError, createRouterTransport } from "@connectrpc/connect";
import { IamService, TeamRole } from "@knowcel/iam-api/knowcel/iam/v1/iam_pb";
import {
  type ConnectorInstance,
  type ConnectorService,
  IngestionService,
  ConnectorServiceStatus as Status,
} from "@knowcel/ingestion-api/knowcel/ingestion/v1/ingestion_pb";
import type { CurrentUser } from "@knowcel/module-sdk";
import { renderModule } from "@knowcel/module-sdk/testing";
import { expectNoAxeViolations } from "@knowcel/ui/testing";
import { polyfillDialog } from "@knowcel/ui/testing/dialog";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import ingestion from "./index.tsx";
import { serviceState } from "./registry.ts";

const admin: CurrentUser = {
  id: "alice",
  email: "alice@example.com",
  displayName: "Alice",
  platformAdmin: true,
};

type Req = {
  id: string;
  spec: { name: string; settings: Record<string, unknown> };
  [key: string]: unknown;
};

/** The first request a fake RPC received. */
function first<T>(fn: { mock: { calls: unknown[][] } }): T {
  return fn.mock.calls[0]?.[0] as T;
}

const now = Math.floor(Date.now() / 1000);

const schema = {
  type: "object",
  required: ["base_url"],
  properties: {
    base_url: { type: "string", title: "Base URL", description: "Where the wiki lives." },
    token: { type: "string", title: "API token", writeOnly: true },
    pages: { type: "integer", title: "Pages" },
    space: { type: "string", title: "Space", enum: ["eng", "ops"] },
    archived: { type: "boolean", title: "Include archived" },
  },
};

function service(over: Partial<ConnectorService> = {}) {
  return {
    id: "s1",
    name: "Wiki",
    url: "https://wiki.example.com",
    kind: "wiki",
    version: "1.2.0",
    description: "Reads a wiki",
    status: Status.APPROVED,
    registered: true,
    capabilities: ["sync", "search"],
    settingsSchema: schema,
    lastSeenTime: { seconds: BigInt(now - 10) },
    ...over,
  } as ConnectorService;
}

function instance(over: Partial<ConnectorInstance> = {}) {
  return {
    id: "i1",
    serviceId: "s1",
    name: "Engineering wiki",
    public: true,
    teamIds: [],
    sync: true,
    liveSearch: false,
    intervalSeconds: 3600,
    settings: { base_url: "https://wiki.example.com" },
    secretKeys: ["token"],
    ...over,
  } as unknown as ConnectorInstance;
}

/** An in-memory registry whose calls the tests inspect. */
function registry(services: ConnectorService[], instances: ConnectorInstance[] = []) {
  const calls = {
    approve: vi.fn(),
    reject: vi.fn(),
    remove: vi.fn(),
    token: vi.fn(),
    add: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    del: vi.fn(),
    test: vi.fn(),
  };
  const transport = createRouterTransport(({ service: serve }) => {
    serve(IngestionService, {
      listConnectors: () => ({ connectors: [] }),
      listConnectorServices: () => ({ services }),
      listConnectorInstances: () => ({ instances }),
      approveConnectorService: (r) => {
        calls.approve(r);
        return {};
      },
      rejectConnectorService: (r) => {
        calls.reject(r);
        return {};
      },
      removeConnectorService: (r) => {
        calls.remove(r);
        return {};
      },
      createRegistrationToken: (r) => {
        calls.token(r);
        return { id: "t1", token: "kc_secret_token", expireTime: { seconds: BigInt(now + 86400) } };
      },
      addConnectorService: (r) => {
        calls.add(r);
        return { service: service() };
      },
      createConnectorInstance: (r) => {
        calls.create(r);
        return { instance: instance({ name: r.spec?.name }) };
      },
      updateConnectorInstance: (r) => {
        calls.update(r);
        return { instance: instance() };
      },
      deleteConnectorInstance: (r) => {
        calls.del(r);
        return {};
      },
      testConnectorInstance: (r) => {
        calls.test(r);
        return calls.test.mock.results.length > 5
          ? { ok: true }
          : { ok: false, problems: [{ setting: "base_url", message: "Cannot reach it" }] };
      },
    });
    serve(IamService, {
      listMyTeams: () => ({
        teams: [{ id: "t-eng", name: "Engineering", role: TeamRole.MEMBER }],
      }),
    });
  });
  return { transport, calls };
}

const open = (transport: ReturnType<typeof registry>["transport"]) =>
  renderModule(ingestion, transport, "/connectors", admin);

describe("services", () => {
  beforeAll(polyfillDialog);

  it("tells online, pending, offline and rejected services apart by word", () => {
    expect(serviceState(service())).toBe("online");
    expect(serviceState(service({ lastSeenTime: undefined }))).toBe("offline");
    expect(serviceState(service({ lastSeenTime: { seconds: BigInt(now - 3600) } as never }))).toBe(
      "offline",
    );
    expect(serviceState(service({ status: Status.PENDING }))).toBe("pending");
    expect(serviceState(service({ status: Status.REJECTED }))).toBe("rejected");
  });

  it("lists the services with their state", async () => {
    const { transport } = registry([
      service(),
      service({ id: "s2", name: "Drive", status: Status.PENDING, lastSeenTime: undefined }),
      service({ id: "s3", name: "Old", lastSeenTime: { seconds: BigInt(now - 3600) } as never }),
    ]);
    const { container } = open(transport);
    const list = await screen.findByRole("list", { name: "Connector services" });
    const rows = within(list).getAllByRole("listitem");
    expect(within(rows[0] as HTMLElement).getByText("Online")).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText("Pending approval")).toBeTruthy();
    expect(within(rows[2] as HTMLElement).getByText("Offline")).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText("https://wiki.example.com")).toBeTruthy();
    await expectNoAxeViolations(container);
  });

  it("approves a pending service", async () => {
    const { transport, calls } = registry([service({ id: "p", status: Status.PENDING })]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Approve Wiki" }));
    await waitFor(() => expect(calls.approve).toHaveBeenCalledOnce());
    expect(first<Req>(calls.approve).id).toBe("p");
  });

  it("asks before approving a service at an http address, and allows http then", async () => {
    const { transport, calls } = registry([
      service({ id: "h", url: "http://svc.local", status: Status.PENDING }),
    ]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Approve Wiki" }));
    expect(calls.approve).not.toHaveBeenCalled();
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/not encrypted/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve over http" }));
    await waitFor(() => expect(calls.approve).toHaveBeenCalledOnce());
    expect(first<{ allowHttp: boolean }>(calls.approve).allowHttp).toBe(true);
  });

  it("rejects a pending service", async () => {
    const { transport, calls } = registry([service({ id: "p", status: Status.PENDING })]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Reject Wiki" }));
    await waitFor(() => expect(calls.reject).toHaveBeenCalledOnce());
  });

  it("asks before removing a service", async () => {
    const { transport, calls } = registry([service()]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Remove Wiki" }));
    expect(calls.remove).not.toHaveBeenCalled();
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/deletes all of its connectors/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(calls.remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Remove Wiki" }));
    fireEvent.click(await screen.findByRole("button", { name: "Remove service" }));
    await waitFor(() => expect(calls.remove).toHaveBeenCalledOnce());
  });

  it("shows a registration token once, with a copy button", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const { transport, calls } = registry([service()]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Create registration token" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("Label"), { target: { value: "wiki" } });
    fireEvent.change(within(dialog).getByLabelText("Valid for"), { target: { value: "3600" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Create token" }));
    const token = (await within(dialog).findByLabelText("Registration token")) as HTMLInputElement;
    expect(token.value).toBe("kc_secret_token");
    expect(token.readOnly).toBe(true);
    expect(first<Req>(calls.token)).toMatchObject({ label: "wiki", ttlSeconds: 3600 });
    fireEvent.click(within(dialog).getByRole("button", { name: "Copy token" }));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("kc_secret_token"));
    expect(await within(dialog).findByText("Copied")).toBeTruthy();
    // Once closed, the token is gone.
    fireEvent.click(within(dialog).getByRole("button", { name: "Done" }));
    fireEvent.click(screen.getByRole("button", { name: "Create registration token" }));
    expect(await screen.findByLabelText("Label")).toBeTruthy();
    expect(screen.queryByDisplayValue("kc_secret_token")).toBeNull();
  });

  it("adds a service by URL", async () => {
    const { transport, calls } = registry([]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: /Add service by URL/ }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText("Service URL"), {
      target: { value: "http://svc.local" },
    });
    fireEvent.change(within(dialog).getByLabelText("Secret"), { target: { value: "s3cret" } });
    fireEvent.click(within(dialog).getByLabelText(/Allow http/));
    fireEvent.click(within(dialog).getByRole("button", { name: "Add service" }));
    await waitFor(() => expect(calls.add).toHaveBeenCalledOnce());
    expect(first<Req>(calls.add)).toMatchObject({
      url: "http://svc.local",
      secret: "s3cret",
      allowHttp: true,
    });
  });

  it("explains how to register a service when there are none", async () => {
    const { transport } = registry([]);
    const { container } = open(transport);
    expect(await screen.findByText(/No services yet. Create a registration token/)).toBeTruthy();
    await expectNoAxeViolations(container);
  });

  it("offers a retry when the services cannot be loaded", async () => {
    let fail = true;
    const transport = createRouterTransport(({ service: serve }) => {
      serve(IngestionService, {
        listConnectors: () => ({ connectors: [] }),
        listConnectorInstances: () => ({ instances: [] }),
        listConnectorServices: () => {
          if (fail) throw new ConnectError("down", Code.Unavailable);
          return { services: [service()] };
        },
      });
    });
    open(transport);
    expect(await screen.findByText(/Connectors are not available right now/)).toBeTruthy();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("list", { name: "Connector services" })).toBeTruthy();
  });
});

describe("configured connectors", () => {
  beforeAll(polyfillDialog);

  it("lists them with what they do and who can read them", async () => {
    const { transport } = registry(
      [service()],
      [
        instance(),
        instance({
          id: "i2",
          name: "Ops",
          public: false,
          teamIds: ["t-eng"],
          sync: false,
          liveSearch: true,
        }),
      ],
    );
    open(transport);
    const list = await screen.findByRole("list", { name: "Configured connectors" });
    const rows = within(list).getAllByRole("listitem");
    expect(within(rows[0] as HTMLElement).getByText("Syncs every hour")).toBeTruthy();
    expect(within(rows[0] as HTMLElement).getByText(/Everyone can read it/)).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText("Live search")).toBeTruthy();
    expect(within(rows[1] as HTMLElement).getByText(/Teams: Engineering/)).toBeTruthy();
  });

  it("says what to do first when no service is approved", async () => {
    const { transport } = registry([service({ status: Status.PENDING })]);
    open(transport);
    expect(await screen.findByText(/Approve a service above first/)).toBeTruthy();
    expect(
      (screen.getByRole("button", { name: /Add connector/ }) as HTMLButtonElement).disabled,
    ).toBe(true);
  });

  it("invites to add one when there are none", async () => {
    const { transport } = registry([service()]);
    open(transport);
    expect(await screen.findByText(/Add one to sync a system/)).toBeTruthy();
  });

  it("creates a connector from the service's settings schema, with a write-only secret", async () => {
    const { transport, calls } = registry([service()]);
    const { container } = open(transport);
    const add = await screen.findByRole("button", { name: /Add connector/ });
    await waitFor(() => expect((add as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(add);
    const dialog = await screen.findByRole("dialog");
    const d = within(dialog);

    // Submitting without a name and settings says what to fix.
    fireEvent.click(d.getByRole("button", { name: "Save connector" }));
    expect(await d.findByText("Give the connector a name")).toBeTruthy();
    expect(d.getByText("Base URL is required")).toBeTruthy();
    expect(calls.create).not.toHaveBeenCalled();

    expect((d.getByLabelText(/API token/) as HTMLInputElement).type).toBe("password");
    expect(d.getByLabelText("Space")).toBeTruthy();
    expect(d.getByLabelText("Include archived")).toBeTruthy();
    expect(d.getByText(/sees what a live search returns/)).toBeTruthy();

    fireEvent.change(d.getByLabelText("Name"), { target: { value: "Team wiki" } });
    fireEvent.change(d.getByLabelText(/Base URL/), { target: { value: "https://w.example" } });
    fireEvent.change(d.getByLabelText(/API token/), { target: { value: "tok" } });
    fireEvent.change(d.getByLabelText("Pages"), { target: { value: "5" } });
    fireEvent.change(d.getByLabelText("Space"), { target: { value: "ops" } });
    fireEvent.click(d.getByLabelText("Live search", { exact: false }));
    fireEvent.click(d.getByLabelText(/^Team/));
    fireEvent.click(await d.findByLabelText("Engineering"));
    await expectNoAxeViolations(container);

    fireEvent.click(d.getByRole("button", { name: "Save connector" }));
    await waitFor(() => expect(calls.create).toHaveBeenCalledOnce());
    expect(first<Req>(calls.create)).toMatchObject({
      serviceId: "s1",
      spec: {
        name: "Team wiki",
        public: false,
        teamIds: ["t-eng"],
        sync: true,
        liveSearch: true,
        intervalSeconds: 3600,
        settings: {
          base_url: "https://w.example",
          token: "tok",
          pages: 5,
          space: "ops",
          archived: false,
        },
      },
    });
  });

  it("tests the connection and shows the problem next to its setting", async () => {
    const { transport, calls } = registry([service()]);
    open(transport);
    const add = await screen.findByRole("button", { name: /Add connector/ });
    await waitFor(() => expect((add as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(add);
    const d = within(await screen.findByRole("dialog"));
    fireEvent.change(d.getByLabelText(/Base URL/), { target: { value: "https://nope" } });
    fireEvent.click(d.getByRole("button", { name: "Test connection" }));
    expect(await d.findByText("Cannot reach it")).toBeTruthy();
    expect(d.getByText("The test failed.")).toBeTruthy();
    expect(first<Req>(calls.test)).toMatchObject({
      serviceId: "s1",
      settings: { base_url: "https://nope" },
    });
    expect(d.getByLabelText(/Base URL/).getAttribute("aria-invalid")).toBe("true");
  });

  it("never shows a stored secret when editing, and keeps it when left empty", async () => {
    const { transport, calls } = registry([service()], [instance()]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Edit Engineering wiki" }));
    const d = within(await screen.findByRole("dialog"));
    const token = d.getByLabelText(/API token/) as HTMLInputElement;
    expect(token.value).toBe("");
    expect(d.getByText(/A value is stored; leave this empty to keep it/)).toBeTruthy();
    expect((d.getByLabelText("Service") as HTMLSelectElement).disabled).toBe(true);
    fireEvent.change(d.getByLabelText("Name"), { target: { value: "Renamed" } });
    fireEvent.click(d.getByRole("button", { name: "Save connector" }));
    await waitFor(() => expect(calls.update).toHaveBeenCalledOnce());
    const req = first<Req>(calls.update);
    expect(req.id).toBe("i1");
    expect(req.spec.name).toBe("Renamed");
    expect(req.spec.settings.token).toBeUndefined();
  });

  it("shows the violations of a rejected save next to the fields", async () => {
    const transport = createRouterTransport(({ service: serve }) => {
      serve(IngestionService, {
        listConnectors: () => ({ connectors: [] }),
        listConnectorServices: () => ({ services: [service()] }),
        listConnectorInstances: () => ({ instances: [] }),
        createConnectorInstance: () => {
          throw new ConnectError("exists", Code.AlreadyExists);
        },
      });
    });
    open(transport);
    const add = await screen.findByRole("button", { name: /Add connector/ });
    await waitFor(() => expect((add as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(add);
    const d = within(await screen.findByRole("dialog"));
    fireEvent.change(d.getByLabelText("Name"), { target: { value: "Dup" } });
    fireEvent.change(d.getByLabelText(/Base URL/), { target: { value: "https://w" } });
    fireEvent.click(d.getByRole("button", { name: "Save connector" }));
    expect(await d.findByText(/A connector with this name already exists/)).toBeTruthy();
  });

  it("asks before deleting a connector", async () => {
    const { transport, calls } = registry([service()], [instance()]);
    open(transport);
    fireEvent.click(await screen.findByRole("button", { name: "Delete Engineering wiki" }));
    expect(calls.del).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole("button", { name: "Delete connector" }));
    await waitFor(() => expect(calls.del).toHaveBeenCalledOnce());
    expect(first<Req>(calls.del).id).toBe("i1");
  });

  it("offers a retry when the connectors cannot be loaded", async () => {
    const transport = createRouterTransport(({ service: serve }) => {
      serve(IngestionService, {
        listConnectors: () => ({ connectors: [] }),
        listConnectorServices: () => ({ services: [service()] }),
        listConnectorInstances: () => {
          throw new ConnectError("down", Code.Unavailable);
        },
      });
    });
    open(transport);
    expect(await screen.findByText(/Connectors are not available right now/)).toBeTruthy();
    expect(screen.getByRole("button", { name: "Try again" })).toBeTruthy();
  });
});

# Connectors

Connectors bring information from other systems, such as an engineering or a logistics system, into chat. This page explains what they add to an answer and how to try them. Platform admins set connectors up under **Connectors** in the sidebar, as described below, and watch their health there too (see [Connectors](ingestion.md#connectors)).

## What connectors add to an answer

A connector works in one of two ways, or both:

- **Synced**: its content is copied into your documents and kept up to date. Answers cite it like any other document, and you can open it under [Documents](documents.md).
- **Live**: nothing is copied. When you ask a question, Knowcelium asks the connected system at that moment, which suits content that changes quickly, such as the status of a shipment. Answers cite it as a [source from a connected system](chat.md#sources-from-connected-systems) with a **Live** label.

Because both kinds are in the same chat, one question can use several systems, for example a change request from the engineering system and the delay of a shipment from the logistics system.

## Try the showcase

The showcase connects two made-up systems of an e-bike maker, Velora Mobility, an engineering system and a logistics system. Your administrator can start it; see the [showcase](../../examples/showcase/README.md) for how and for more questions. To try it:

1. Open **Connectors** and check that `showcase-engineering` and `showcase-logistics` are **Healthy**. A few minutes after the start they may still say **Not synced yet**; wait until they don't.
2. Open **Chat** and select **New chat**.
3. Ask: **Which open change requests affect parts whose supplier has a delayed shipment?**
4. While the answer is prepared, a list under the status line shows each system being searched. When it is done, the answer lists the engineering documents under **Sources** and the logistics system under **Connector sources**.
5. Open **Sources in this chat** in the header to see the connected systems the conversation has used so far.

Other questions that need both systems: **Which open change requests concern parts from our lowest-rated supplier, and why was the change requested?** (answered from synced documents) and **How many torque sensors are in stock and when does Sensora Precision deliver more?**

If a system doesn't answer in time, its entry in the list reads **unavailable**, and the answer is written from the other sources. Ask again in a moment.

## Register a service

A connector service is a program that makes one system available to Knowcelium. It must register itself, or you add it. Platform admins do this under **Connectors**, in the **Services** section. Each service shows its name, address, kind, version, whether it registered itself or was added by URL, what it can do (**sync**, **search**) and when it was last seen.

A service is **Online** while it has been seen within the last few minutes, **Offline** when it has not, **Pending approval** while it waits for you and **Rejected** after you refused it.

To let a service register itself:

1. Select **Create registration token**, give it a label such as the service's name and choose how long it stays valid.
2. Select **Create token**. The token is shown once; select **Copy token** and give it to the service's operator before you close the dialog. A token works once.
3. When the service starts, it appears as **Pending approval**. Check its name and address, then select **Approve**, or **Reject** if you don't know it. For a service at an http address, Knowcelium first asks you to confirm, because settings and secrets are then sent unencrypted. An approved service is online after its next heartbeat. A rejected service can register again with a new token after you removed it.

To add a service yourself, select **Add service by URL**, enter its address and, if it checks one, its secret, and select **Add service**. The secret is stored encrypted and never shown again. An address that starts with http needs **Allow http**, because settings and secrets are then sent unencrypted. If the address is refused or the service doesn't answer as a connector service, the dialog says why.

To remove a service, select **Remove** next to it and confirm. Its connectors are deleted too; the documents they synced stay.

If the list can't be loaded, the section says so and offers **Try again**. Until there is a service, it explains how to register one.

## Set up a connector

A connector is one configured use of an approved service, for example one wiki space.

1. In **Configured connectors**, select **Add connector**. The button is off until a service is approved.
2. Enter a **Name** and choose the **Service**. The form then shows the settings that service asks for. Required ones are marked. A secret setting, such as an API token, is a password field.
3. Select **Test connection** to have the service check the settings without saving anything. Problems show next to the setting they belong to.
4. Under **Who can read it**, choose **Public** or **Team** and the teams. Only people who may read a connector see its documents and its live search results.
5. Under **What it does**, turn on **Sync into documents** and set the seconds between syncs (at least 60), or **Live search**, or both. With live search, Knowcelium asks the service whenever someone chats, and everyone who may read the connector sees what it returns.
6. Select **Save connector**.

A connector that syncs appears in **Sync status** with its health once its first sync has run; see [Fix an unhealthy connector](ingestion.md#fix-an-unhealthy-connector).

To change a connector, select **Edit**. A stored secret is never shown: leave its field empty to keep the value, or type a new one to replace it. The service of a connector can't be changed. To delete a connector, select **Delete** and confirm; the documents it synced stay.

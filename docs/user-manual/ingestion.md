# Upload

The Upload page is where you add files to your documents. Knowcelium uploads each file, reads its text, splits it into passages and prepares them for search and chat.

## Upload documents

The page shows two steps above the upload area, and marks the one you are on:

1. **Choose files**: drop one or more files onto the upload area, or select **Choose files** and pick them. Until you have chosen files, step 2 is greyed out and says **Choose files first.**
2. **Choose who can read them and upload**: once you have chosen files, step 1 shows as done and step 2 takes over. Your files are listed with their sizes; select the **X** next to one to remove it. Choose who can read the files under **Who can read this?**, then select **Upload**. **Nothing is uploaded until you select Upload.** **Cancel** drops the files you added.

After **Upload** or **Cancel** the page is back at step 1 for the next batch, and your keyboard focus goes to **Choose files**. Each uploaded file gets a row under **Uploads** with a progress bar. Files wait their turn (**Waiting**) when several are uploading. On a narrow screen the two steps are stacked.

**Public** is preselected: every signed-in user can read the files. Choose **Team** to limit them to you and the members of the teams you tick; at least one team is required. If you belong to no team, or teams can't be looked up for a moment, only **Public** is available. Each file's row shows **Public**, or **Team:** and the teams it was added with. You can change who can read a document later, on [its page](sharing-documents.md#share-a-document-with-teams).

If a row says **Upload failed** because a chosen team isn't available, it may be a team you created or joined a moment ago, which can take up to half a minute to work here. Select **Retry upload** a little later.

Knowcelium accepts PDF, Word (.docx), HTML, Markdown and plain text files, including CSV, JSON, YAML and reStructuredText, of up to 50 MiB each (your administrator may have set another limit or allowed fewer types). From an HTML page Knowcelium reads the title and the main article, without menus and footers. Scanned PDFs without a text layer have no text to read and end up with no passages, unless your administrator has turned on text recognition (OCR); then Knowcelium reads those pages from their image, which makes processing slower and may misread poor scans.

Keep the page open until every file shows a processing status. Closing the tab, or leaving the page before a file has started uploading, can stop that file's upload. While a file is still waiting or uploading, Knowcelium asks before you leave: in the app, a dialog **Leave while uploading?** with **Cancel** to stay and **Leave page** to go; when you close or reload the tab, your browser asks. Once every file is on its way, or when nothing is uploading, it never asks.

## Follow the processing of a file

After the upload, each file goes through these statuses under **Uploads**:

- **Queued**: waiting to be processed.
- **Processing**: Knowcelium is reading the text and preparing the passages. A progress bar shows how far it got and a word shows the current step: **Reading** the file, **Splitting** the text into passages, **Indexing** the passages for search (the longest step for large files) and **Saving** them.
- **Ready**: the file is in your documents. The row shows how many passages it was split into.
- **Failed**: processing stopped. The row shows the reason. See [Retry processing](#retry-processing).

Several files can be processed at the same time, so more than one row may show **Processing** while others wait as **Queued**.

Under **Uploads**, the name of a file or web page whose processing has started links to its document, and the row shows who can read it (**Public**, or **Team:** and the team names). The link stays after you reload the page.

When a file is ready, a notification says "*file* added"; when it fails, it says "Couldn't process *file*". The message appears for a few seconds and stays in the [notifications panel](notifications.md), where selecting it opens the document. While you are on this page, a screen reader also announces the result. If Knowcelium is in a background tab, your browser can show the notification too; you choose that under **Uploads** in the panel's settings, where you can also turn these notifications off. The document also appears under [Documents](documents.md), where its status follows the same steps and the same words.

A [new version of a document](documents.md#replace-a-document-with-a-new-version) is uploaded from the document's page. Under **Uploads** it takes over the document's row, with the new file's name, and goes through the same statuses.

## Who can see your uploads

Your uploads are private: the list under **Uploads** shows only the files you uploaded, and only you can follow or retry their processing. Other people signed in to Knowcelium never see your uploads, and you never see theirs. Sharing a document with a team lets its members read the document, not follow your upload.

## Cancel an upload

Select the **×** button at the end of the file's row while it is waiting or uploading. The upload stops and the row disappears.

## Fix a failed upload

If the connection breaks, the row shows **Upload failed** with the reason.

1. Select **Retry upload** to send the file again.
2. Or select **×** to dismiss the row.

## Files that can't be uploaded

A file Knowcelium can't read, such as an image or a PowerPoint presentation, shows "Not supported (PDF, Word, HTML, Markdown or plain text)" and isn't uploaded. Select **×** to dismiss it. Save the content as PDF, Word or plain text and upload that instead.

Some files are refused when the upload starts. The row shows why, and the file isn't uploaded:

- "The file is empty": add content to the file and upload it again.
- "The file is larger than the limit of 50 MiB" (or the limit set for Knowcelium): split the file into smaller ones, or for a PDF, save it with smaller images.
- "Files of type *type* are not accepted": Knowcelium doesn't take this kind of file. Save the content in one of the accepted formats and upload that instead.

Select **×** to dismiss the row.

## A file that changed during its upload

Knowcelium checks that the file it received is exactly the file you picked. If it isn't, for example because the file was changed on your computer while it was uploading or was damaged on the way, the row shows **Failed** with "The uploaded file does not match its checksum" and the file isn't processed. Upload the file again; **Retry processing** would only process the damaged copy again.

## Retry processing

A file whose processing failed shows the reason and a **Retry processing** button.

1. Select **Retry processing**.
2. The status changes to **Queued** and the file is processed again from the uploaded copy; you don't need to upload it again.

You can also get here from the document: when processing of a document, or of its new version, failed, its page shows the reason with **View job and retry processing**. That opens **Upload** with the document's row highlighted, where **Retry processing** is. If the row isn't there, because many uploads came after it, the page says so; open the document again from [Documents](documents.md).

If it fails again with the same reason, the file itself is probably the problem, for example a damaged PDF. If the reason says a service isn't available, check [Models](models.md) and try again later.

## Connectors

A connector keeps your documents in step with an external system, such as a wiki or a drive: it adds documents for new items, replaces the ones that changed and removes the ones that are gone. Platform admins see the connectors under **Connectors** in the sidebar; other people don't see the entry, and the page tells them that only platform admins can see the connectors. Platform admins also register services and set connectors up on this page; see [Set up a connector](connectors.md#set-up-a-connector). The **Sync status** table at the bottom of the page shows how the connectors are doing.

Each row shows:

- **Connector**: its name and the kind of system it reads. A connector that is switched off shows **Disabled**, and it does not sync. A connector whose settings are invalid shows **Invalid settings** and does not sync until your administrator corrects them. Neither has a **What to do** link.
- **Health**: one of the states below, as an icon and a word. Unless a connector is healthy, a **What to do** link takes you to [Fix an unhealthy connector](#fix-an-unhealthy-connector).
- **Last successful sync**: how long ago the connector last synced without failing (hover for the exact time), or **Never**.
- **Documents**: how many documents the connector keeps in sync.
- **Last error**: why the last sync failed, or a note about it, such as files that were skipped. **None** when it went through cleanly.

The list refreshes by itself every half minute. On a narrow screen the table scrolls sideways inside its card. Until something has synced, the table says **Nothing has synced yet**. If the list can't be loaded, the page says so and offers **Try again**.

## Fix an unhealthy connector

Health says whether a connector keeps its documents up to date.

- **Healthy**: the last sync succeeded and it was recent. Nothing to do. A note under **Last error** (for example about empty files that were skipped) is only information.
- **Degraded**: the last sync worked for some items and failed for others. **Last error** names the first one that failed. Fix that item in the source system or ask your administrator; the next sync tries again, and the connector turns healthy when all items work.
- **Failing**: the last sync failed. **Last error** says why, for example that the system can't be reached or that the connector's owner is no longer a platform admin. Fix what it names, or hand the message to your administrator. The connector tries again at the next sync.
- **Stale**: the connector has not synced for more than twice its usual interval, whatever its last result was, so its documents may be out of date. The part of Knowcelium that runs connectors is probably down or stuck; ask your administrator to check it.
- **Not synced yet**: the connector has not run so far. This is normal for a few minutes after it was set up or the system restarted. If it stays this way, ask your administrator to check its settings.

The documents a connector created stay available while it is unhealthy; they only get no updates.

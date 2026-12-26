import { useState } from "react";
import { useApi } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type Delivery = {
  id: string; messageId: string; received: string; outcome: string; reason: string;
  attempts: number; kind: string; record: string; revision: number; files: string[];
};
type MailView = { offset: number; more: boolean; sender: string; bearer?: string; deliveries: Delivery[] };

export function BookingEmail({ connection, production }: { connection: string; production: boolean }) {
  const path = "/booking/accounts/" + connection + "/email";
  return <section>
    <h2>Booking email</h2>
    <RecordView<MailView> path={path}>{value =>
      <><p>{production ? "Use the approved sender and a trusted relay that verifies each original booking notice." : "Use a trusted relay with synthetic notifications only."} Revoke Email above to stop intake and retire the relay key.</p>
      <EmailReview path={path} connection={connection} initial={value} /></>
    }</RecordView>
  </section>;
}

function EmailReview({ path, connection, initial }: { path: string; connection: string; initial: MailView }) {
  const api = useApi();
  const [view, setView] = useState(initial);
  const { save, saving, error } = useSave();
  const submit = (body?: object, offset = view.offset) => void save(async () => {
    setView(await api<MailView>(path + "?offset=" + offset, body ? { method: "POST", body } : {}));
  });
  return <>
    <form className="task-form" onSubmit={event => {
      event.preventDefault();
      const sender = new FormData(event.currentTarget).get("sender");
      if (!view.sender || window.confirm("Replace the current relay key? The old key stops working immediately.")) {
        submit({ action: "rotate", sender });
      }
    }}>
      <label>Verified sender address<input name="sender" type="email" required maxLength={254}
        key={view.sender} defaultValue={view.sender} placeholder="notifications@example.test" /></label>
      <button disabled={saving}>{view.sender ? "Replace relay key" : "Authorize relay"}</button>
    </form>
    {view.sender && <details open={!!view.bearer}>
      <summary>Delivery settings for {view.sender}</summary>
      <p>Send verified notifications to this endpoint as message/rfc822.</p>
      <code style={{ overflowWrap: "anywhere" }}>{location.origin}/api/v1/booking/email/{connection}</code>
      {view.bearer && <>
        <p>Store the private bearer key now. Reve only displays it once.</p>
        <code style={{ overflowWrap: "anywhere" }}>{view.bearer}</code>
        <p><button type="button" className="secondary" onClick={() => setView({ ...view, bearer: undefined })}>Hide key</button></p>
      </>}
    </details>}
    {error && <p className="error" role="alert">{error}</p>}
    <h3>Notification history</h3>
    <p>Review unmatched mail in the authorized mailbox. Correct the mapping or source before retrying. Payouts require separate reconciliation.</p>
    <button className="secondary" disabled={saving} onClick={() => submit(undefined, 0)}>Refresh notifications</button>
    {!view.deliveries.length && <p>No email received yet.</p>}
    {view.deliveries.map(d => <article key={d.id} style={{ overflowWrap: "anywhere" }}>
      <p><strong>{d.outcome === "review" ? "Needs review" : d.kind + " · " + d.outcome}</strong>
        {" · "}{new Date(d.received).toLocaleString()}<br/>{d.messageId}</p>
      {d.reason ? <>
        <p>{d.reason} Attempts · {d.attempts}</p>
        <button className="secondary" disabled={saving || !view.sender} onClick={() => submit({ action: "retry", delivery: d.id })}>Retry import</button>
      </> : <p>{d.record} · revision {d.revision}</p>}
      {d.files.map((file, index) => <p key={file}>
        <a href={api.media("/api/v1" + path + "/files/" + file)} download>Download untrusted attachment {index + 1}</a>
      </p>)}
    </article>)}
    {(view.more || view.offset > 0) && <div className="work-actions">
      <button className="secondary" disabled={saving || view.offset === 0} onClick={() => submit(undefined, view.offset - 50)}>Previous notifications</button>
      <button className="secondary" disabled={saving || !view.more} onClick={() => submit(undefined, view.offset + 50)}>Next notifications</button>
    </div>}
  </>;
}

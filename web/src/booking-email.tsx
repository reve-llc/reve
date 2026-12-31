import { tr, labelFor, locale } from "./i18n";
import { useState } from "react";
import { useApi } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type Delivery = {
  id: string; messageId: string; received: string; outcome: string; reason: string;
  attempts: number; parser: string; retryable: boolean; kind: string; record: string; revision: number; files: string[];
};
type MailView = {
  offset: number; more: boolean; sender: string; approvedSender: string; bearer?: string;
  address: string; testedAt: string | null; verifiedAt: string | null; problem: string; deliveries: Delivery[];
};

export function BookingEmail({ connection, production }: { connection: string; production: boolean }) {
  const path = "/booking/accounts/" + connection + "/email";
  return <section>
    <h2 id="booking-email">{tr("Booking email")}</h2>
    <RecordView<MailView> path={path}>{value =>
      <EmailReview path={path} connection={connection} initial={value} production={production} />
    }</RecordView>
  </section>;
}

function EmailReview({ path, connection, initial, production }: { path: string; connection: string; initial: MailView; production: boolean }) {
  const api = useApi();
  const [view, setView] = useState(initial);
  const { save, saving, error } = useSave();
  const submit = (body?: object, offset = view.offset) => void save(async () => {
    setView(await api<MailView>(path + "?offset=" + offset, body ? { method: "POST", body } : {}));
  });
  return <>
    {!production && <p>{tr("Synthetic only. Use the test relay with sample notifications. This address cannot receive real mail.")}</p>}
    {view.problem && <p className="error" role="alert">{labelFor(view.problem)}</p>}
    {view.address && <>
      <p style={{ overflowWrap: "anywhere" }}>{tr("Forwarding address")}<br/><strong>{view.address}</strong></p>
      <p role="status">{view.testedAt ? tr("Test received ·") + " " + new Date(view.testedAt).toLocaleString(locale()) : tr("Waiting for a test delivery")}
        <br/>{view.verifiedAt ? (production ? tr("Last verified sender") : tr("Last simulated sender")) + " · " + new Date(view.verifiedAt).toLocaleString(locale()) : tr("No verified notifications yet")}</p>
      <ol>
        <li>{tr("Give the relay operator the address and delivery settings below.")}</li>
        <li>{tr("Forward only reservation notices from")} <strong>{view.sender}</strong> {tr("for this account. Complete any forwarding confirmation with the mailbox operator.")}</li>
        <li>{tr("Ask the operator to route a plain text")} <strong>{tr("Reve forwarding test")}</strong> {tr("through this address in test mode. Refresh below. A test cannot change a stay.")}</li>
      </ol>
      <p>{tr("If no test arrives, check the destination, relay key and forwarding rule. Verify occupancy on the channel before accepting a booking.")}</p>
      <details open={!!view.bearer}>
        <summary>{tr("Relay delivery settings")}</summary>
        <p>{tr("Send")} {production ? tr("signed") : tr("simulated")} {tr("notifications to this endpoint as message/rfc822.")}</p>
        <code style={{ overflowWrap: "anywhere" }}>{location.origin}/api/v1/booking/email/{connection}</code>
        {view.bearer && <>
          <p>{tr("Store the private bearer key now. Reve only displays it once.")}</p>
          <code style={{ overflowWrap: "anywhere" }}>{view.bearer}</code>
          <p><button type="button" className="secondary" onClick={() => setView({ ...view, bearer: undefined })}>{tr("Hide key")}</button></p>
        </>}
      </details>
    </>}
    <form className="task-form" onSubmit={event => {
      event.preventDefault();
      const sender = new FormData(event.currentTarget).get("sender");
      if (!view.sender || window.confirm(tr("Replace the forwarding address and relay key? Old deliveries awaiting review will need to be forwarded again."))) {
        submit({ action: "rotate", sender }, 0);
      }
    }}>
      <label>{tr("Permitted sender")}<input name="sender" type="email" required maxLength={254} readOnly={production}
        key={view.sender} defaultValue={view.approvedSender || view.sender || "notifications@example.test"} /></label>
      <button disabled={saving}>{view.sender ? tr("Replace forwarding address") : tr("Create forwarding address")}</button>
      {view.sender && <button className="secondary" type="button" disabled={saving} onClick={() => {
        if (window.confirm(tr("Stop forwarding and retire this relay key? Existing stays remain protected. Pending reviews will need a new delivery."))) {
          submit({ action: "revoke" }, 0);
        }
      }}>{tr("Revoke address")}</button>}
    </form>
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    <h3>{tr("Notification history")}</h3>
    {view.deliveries.some(d => d.outcome === "review") && <p role="alert" className="error">{tr("Email needs review. Check disputed dates on the channel before accepting another stay.")}</p>}
    <p>{tr("Review unmatched mail in the authorized mailbox. Correct the mapping or source before retrying. Payouts require separate reconciliation.")}</p>
    <button className="secondary" disabled={saving} onClick={() => submit(undefined, 0)}>{tr("Refresh notifications")}</button>
    {!view.deliveries.length && <p>{tr("No email received yet.")}</p>}
    {view.deliveries.map(d => <article key={d.id} style={{ overflowWrap: "anywhere" }}>
      <p><strong>{d.outcome === "review" ? tr("Needs review") : labelFor(d.kind) + " · " + labelFor(d.outcome)}</strong>
        {" · "}{new Date(d.received).toLocaleString(locale())} · {d.parser}<br/>{d.messageId}</p>
      {d.reason ? <>
        <p>{labelFor(d.reason)} {tr("Attempts ·")} {d.attempts}</p>
        {d.retryable ? <button className="secondary" disabled={saving} onClick={() => submit({ action: "retry", delivery: d.id })}>{tr("Retry import")}</button>
          : <p>{tr("The address changed or the original expired. Forward again with a new Message-ID.")}</p>}
      </> : <p>{d.record} {tr("· revision")} {d.revision}</p>}
      {d.files.map((file, index) => <p key={file}>
        <a href={api.media("/api/v1" + path + "/files/" + file)} download>{tr("Download untrusted attachment")} {index + 1}</a>
      </p>)}
    </article>)}
    {(view.more || view.offset > 0) && <div className="work-actions">
      <button className="secondary" disabled={saving || view.offset === 0} onClick={() => submit(undefined, view.offset - 50)}>{tr("Previous notifications")}</button>
      <button className="secondary" disabled={saving || !view.more} onClick={() => submit(undefined, view.offset + 50)}>{tr("Next notifications")}</button>
    </div>}
  </>;
}

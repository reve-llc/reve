import { tr, labelFor, locale } from "./i18n";
import { useRef, useState } from "react";
import { useParams, useSearchParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type BrowserState = {
  account: {channel: string; externalId: string};
  health: string; guidance: string; readAllowed: boolean; replyAllowed: boolean; replies: boolean; replyRule: boolean;
  lastAction: string; lastSuccess?: string; evidence?: string; expires?: string;
  queued: number; held: number; review: number; uncertain: number; confirmed: number; pairing?: string;
};

export function OwnerBrowser() {
  const { id } = useParams();
  const [params] = useSearchParams();
  if (id && params.has("export")) return <ListingExport key={id} connection={id} owner />;
  return <><h1>{tr("Browser authorization")}</h1>
    {id && <BrowserPanel key={id} connection={id} owner />}
  </>;
}

export function BrowserPanel({ connection, owner = false }: { connection: string; owner?: boolean }) {
  const path = "/booking/accounts/" + connection + "/browser";
  return <section>
    <h2>{tr("Owner browser")}</h2>
    <RecordView<BrowserState> path={path}>{initial =>
      <Controls initial={initial} path={path} owner={owner} connection={connection} />}
    </RecordView>
  </section>;
}

function Controls({initial, path, owner, connection}: {initial: BrowserState; path: string; owner: boolean; connection: string}) {
  const api = useApi();
  const [state, update] = useState(initial);
  const {save, saving, error} = useSave();
  const [text, setText] = useState("");
  const last = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  function submit(body?: object) {
    void save(async () => {
      const next = await api<BrowserState>(path, body ? { method: "POST", body } : {});
      update(next);
      if (body) { setText(""); last.current = undefined; }
    });
  }
  return <>
    <p>{tr("Isolated simulation ·")} {state.account.channel} · {state.account.externalId}</p>
    <p role="status"><strong>{labelFor(state.health)}</strong> · {labelFor(state.guidance)}</p>
    {state.lastSuccess && <p>{tr("Last success ·")} {labelFor(state.lastAction)} · {new Date(state.lastSuccess).toLocaleString(locale())}</p>}
    {state.evidence && state.expires && <p>{tr("Permission record")} {state.evidence} {tr("· expires")} {new Date(state.expires).toLocaleString(locale())}</p>}
    {state.readAllowed && state.replyAllowed && <p>{tr("Sample replies ·")} {state.replies && ["healthy", "offline"].includes(state.health) ? tr("Owner authorized sending and verifying") : tr("Owner authorization required")}</p>}
    {state.readAllowed && !state.replyAllowed && <p>{tr("Replies need separate provider permission for sending and checking delivery.")}</p>}
    {!owner && <details><summary>{tr("Owner setup")}</summary>
      <p>{tr("Give the designated Owner this workspace address. Only that Owner can pair a browser.")}</p>
      <input aria-label={tr("Owner setup address")} readOnly value={location.origin + "/workspace/properties/booking-browser/" + connection}/>
    </details>}
    {owner && state.readAllowed && <form className="task-form" onSubmit={e => {
      e.preventDefault();
      submit({action: "authorize", replies: new FormData(e.currentTarget).has("replies")});
    }}>
      <p>{tr("Allow the dedicated browser to read simulated reservations automatically. Pairing again replaces access for the previous browser.")}</p>
      {state.replyAllowed && <label><input type="checkbox" name="replies"/> {tr("Also send and verify Admin replies to the sample guest thread")}</label>}
      <button disabled={saving}>{tr("Authorize reservation reads and pair")}</button>
    </form>}
    {state.pairing && <div>
      <p>{tr("Paste this private key into the local owner browser prompt. It disappears on refresh. Never share it or enter provider credentials.")}</p>
      <input readOnly type="password" aria-label={tr("Private pairing key")} value={state.pairing}/>
      <button className="secondary" onClick={() => void save(() => navigator.clipboard.writeText(state.pairing!))}>{tr("Copy pairing key")}</button>
    </div>}
    <p>{tr("Sample replies ·")} {state.queued} {tr("queued ·")} {state.confirmed} {tr("confirmed")}</p>
    {state.held > 0 && <p>{state.held} {tr("unsent replies stopped when browser access changed. These will never be sent.")}</p>}
    {state.review > 0 && <p role="alert">{state.review} {tr("unresolved after repeated checks. Review the sent thread before asking for another check. Do not resend.")}</p>}
    {!owner && state.review > 0 && state.health === "healthy" && state.replies &&
      <button className="secondary" disabled={saving} onClick={() => submit({action:"recheck"})}>{tr("Check delivery again")}</button>}
    {state.uncertain > 0 && <p role="alert">{state.uncertain} {tr("awaiting independent confirmation. Check the sample thread. Do not resend.")}</p>}
    {!owner && state.replyRule && <p>{tr("Use Routing and costs to apply the saved guest reply rule.")}</p>}
    {!owner && !state.replyRule && state.health === "healthy" && state.replies && state.replyAllowed && !state.review && !state.uncertain && !state.queued && <form className="task-form" onSubmit={e => {
      e.preventDefault();
      const payload = {text: text.trim()};
      last.current = operationFor(last.current, payload);
      submit({action: "reply", operation: last.current.id, ...payload});
    }}>
      <label>{tr("Sample guest reply")}<input value={text} onChange={e => setText(e.target.value)} maxLength={160} required/></label>
      <button disabled={saving || !text.trim()}>{tr("Queue sample reply")}</button>
    </form>}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    <div className="work-actions">
      <button className="secondary" disabled={saving} onClick={() => submit()}>{tr("Refresh browser status")}</button>
      {!["revoked","unpaired"].includes(state.health) &&
        <button className="secondary" disabled={saving} onClick={() => submit({action:"revoke"})}>{tr("Revoke browser access")}</button>}
    </div>
  </>;
}

type ExportScope = {
  account: BrowserState["account"]; property: string; revision: number;
  grant?: { evidence: string; expires: string }; pairing?: string;
};

export function ListingExport({ connection, owner = false }: { connection: string; owner?: boolean }) {
  const path = "/booking/accounts/" + connection + "/listing-export";
  const api = useApi();
  const {save, saving, error} = useSave();
  const [key, setKey] = useState("");
  const [stopped, setStopped] = useState(false);
  function submit(scope: ExportScope, action: "authorize" | "revoke") {
    setKey("");
    setStopped(false);
    void save(async () => {
      const next = await api<ExportScope>(path, {method:"POST", body:{action, grant:scope.grant, revision:scope.revision}});
      setKey(next.pairing ?? "");
      setStopped(action === "revoke");
    });
  }
  return <section>
    {owner ? <h1>{tr("Listing import")}</h1> : <h2>{tr("Owner listing import")}</h2>}
    <RecordView<ExportScope> path={path}>{scope => scope.grant ? <>
      <p><strong>{scope.property} · {scope.account.channel} · {scope.account.externalId}</strong></p>
      <p>{tr("Permission")} {scope.grant.evidence} {tr("· expires")} {new Date(scope.grant.expires).toLocaleString(locale())}</p>
      <p>{tr("Read listing and unit IDs once from an offline report. New listings wait for Admin review. This grants no access to guest details or provider actions.")}</p>
      {owner ? <button disabled={saving} onClick={() => submit(scope,"authorize")}>{tr("Authorize one listing import")}</button> :
        <label>{tr("Share this link with the designated Owner")}<input readOnly value={location.origin + "/workspace/properties/booking-browser/" + connection + "?export=1"}/></label>}
      {key && <>
        <label>{tr("Private one-time key")}<input readOnly value={key}/></label>
        <p>{tr("Use the Owner browser tool within five minutes. Enter the key only at its hidden prompt. Use your approved report file in place of report.html.")}</p>
        <code style={{overflowWrap:"anywhere"}}>npm --prefix scripts/owner-browser start -- {location.origin} {connection} report.html</code>
      </>}
      <div className="work-actions"><button className="secondary" disabled={saving} onClick={() => submit(scope,"revoke")}>{tr("Revoke listing import")}</button></div>
      {stopped && <p role="status">{tr("Import permission revoked.")}</p>}
      {error && <p role="alert" className="error">{labelFor(error)}</p>}
    </> : <p>{tr("Automatic import is unavailable. Use manual entry or an approved free source above.")}</p>}</RecordView>
  </section>;
}

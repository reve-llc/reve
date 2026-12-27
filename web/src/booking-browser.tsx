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
  return <><h1>Browser authorization</h1>
    {id && <BrowserPanel key={id} connection={id} owner />}
  </>;
}

export function BrowserPanel({ connection, owner = false }: { connection: string; owner?: boolean }) {
  const path = "/booking/accounts/" + connection + "/browser";
  return <section>
    <h2>Owner browser</h2>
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
    <p>Isolated simulation · {state.account.channel} · {state.account.externalId}</p>
    <p role="status"><strong>{state.health}</strong> · {state.guidance}</p>
    {state.lastSuccess && <p>Last success · {state.lastAction} · {new Date(state.lastSuccess).toLocaleString()}</p>}
    {state.evidence && state.expires && <p>Permission record {state.evidence} · expires {new Date(state.expires).toLocaleString()}</p>}
    {state.readAllowed && state.replyAllowed && <p>Sample replies · {state.replies && ["healthy", "offline"].includes(state.health) ? "Owner authorized sending and verifying" : "Owner authorization required"}</p>}
    {state.readAllowed && !state.replyAllowed && <p>Replies need separate provider permission for sending and checking delivery.</p>}
    {!owner && <details><summary>Owner setup</summary>
      <p>Give the designated Owner this workspace address. Only that Owner can pair a browser.</p>
      <input aria-label="Owner setup address" readOnly value={location.origin + "/workspace/properties/booking-browser/" + connection}/>
    </details>}
    {owner && state.readAllowed && <form className="task-form" onSubmit={e => {
      e.preventDefault();
      submit({action: "authorize", replies: new FormData(e.currentTarget).has("replies")});
    }}>
      <p>Allow the dedicated browser to read simulated reservations automatically. Pairing again replaces access for the previous browser.</p>
      {state.replyAllowed && <label><input type="checkbox" name="replies"/> Also send and verify Admin replies to the sample guest thread</label>}
      <button disabled={saving}>Authorize reservation reads and pair</button>
    </form>}
    {state.pairing && <div>
      <p>Paste this private key into the local owner browser prompt. It disappears on refresh. Never share it or enter provider credentials.</p>
      <input readOnly type="password" aria-label="Private pairing key" value={state.pairing}/>
      <button className="secondary" onClick={() => void save(() => navigator.clipboard.writeText(state.pairing!))}>Copy pairing key</button>
    </div>}
    <p>Sample replies · {state.queued} queued · {state.confirmed} confirmed</p>
    {state.held > 0 && <p>{state.held} unsent replies stopped when browser access changed. These will never be sent.</p>}
    {state.review > 0 && <p role="alert">{state.review} unresolved after repeated checks. Review the sent thread before asking for another check. Do not resend.</p>}
    {!owner && state.review > 0 && state.health === "healthy" && state.replies &&
      <button className="secondary" disabled={saving} onClick={() => submit({action:"recheck"})}>Check delivery again</button>}
    {state.uncertain > 0 && <p role="alert">{state.uncertain} awaiting independent confirmation. Check the sample thread. Do not resend.</p>}
    {!owner && state.replyRule && <p>Use Routing and costs to apply the saved guest reply rule.</p>}
    {!owner && !state.replyRule && state.health === "healthy" && state.replies && state.replyAllowed && !state.review && !state.uncertain && !state.queued && <form className="task-form" onSubmit={e => {
      e.preventDefault();
      const payload = {text: text.trim()};
      last.current = operationFor(last.current, payload);
      submit({action: "reply", operation: last.current.id, ...payload});
    }}>
      <label>Sample guest reply<input value={text} onChange={e => setText(e.target.value)} maxLength={160} required/></label>
      <button disabled={saving || !text.trim()}>Queue sample reply</button>
    </form>}
    {error && <p role="alert" className="error">{error}</p>}
    <div className="work-actions">
      <button className="secondary" disabled={saving} onClick={() => submit()}>Refresh browser status</button>
      {!["revoked","unpaired"].includes(state.health) &&
        <button className="secondary" disabled={saving} onClick={() => submit({action:"revoke"})}>Revoke browser access</button>}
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
    {owner ? <h1>Listing import</h1> : <h2>Owner listing import</h2>}
    <RecordView<ExportScope> path={path}>{scope => scope.grant ? <>
      <p><strong>{scope.property} · {scope.account.channel} · {scope.account.externalId}</strong></p>
      <p>Permission {scope.grant.evidence} · expires {new Date(scope.grant.expires).toLocaleString()}</p>
      <p>Read listing and unit IDs once from an offline report. New listings wait for Admin review. This grants no access to guest details or provider actions.</p>
      {owner ? <button disabled={saving} onClick={() => submit(scope,"authorize")}>Authorize one listing import</button> :
        <label>Share this link with the designated Owner<input readOnly value={location.origin + "/workspace/properties/booking-browser/" + connection + "?export=1"}/></label>}
      {key && <>
        <label>Private one-time key<input readOnly value={key}/></label>
        <p>Use the Owner browser tool within five minutes. Enter the key only at its hidden prompt. Use your approved report file in place of report.html.</p>
        <code style={{overflowWrap:"anywhere"}}>npm --prefix scripts/owner-browser start -- {location.origin} {connection} report.html</code>
      </>}
      <div className="work-actions"><button className="secondary" disabled={saving} onClick={() => submit(scope,"revoke")}>Revoke listing import</button></div>
      {stopped && <p role="status">Import permission revoked.</p>}
      {error && <p role="alert" className="error">{error}</p>}
    </> : <p>Automatic import is unavailable. Use manual entry or an approved free source above.</p>}</RecordView>
  </section>;
}

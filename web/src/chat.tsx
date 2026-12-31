import { tr, labelFor, locale } from "./i18n";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate, useParams } from "react-router-dom";
import { useApi, APIError, operationFor } from "./api";
import { RecordView } from "./records";
import { scheduleDate } from "./scheduling";

type RecordKind = "job" | "service" | "claim" | "spending" | "income";
type ReferenceInput = { kind: RecordKind; id: string };
type Reference = ReferenceInput & { label: string; jobId?: string };
type Conversation = {
  id: string; propertyId: string; propertyName: string; jobId?: string; subject: string; unreadCount: number;
};
type Message = {
  id: string; sequence: number; authorId: string; author: string; text: string; createdAt: string; reference?: Reference;
};
type Page = { messages: Message[]; hasEarlier: boolean };

type Context = {
  scope: "property" | "job"; propertyId?: string; reference?: ReferenceInput;
};

export function ChatAction({ context, label }: { context: Context; label: string }) {
  const api = useApi();
  const navigate = useNavigate();
  const inFlight = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function open() {
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    try {
      const target = await api<{ conversation: Conversation; reference?: Reference }>("/conversations", {
        method: "POST", body: context,
      });
      navigate("/workspace/chat/" + target.conversation.id, { state: { reference: target.reference } });
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not open chat. Try again.");
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  return <div className="chat-action">
    <button type="button" className="secondary" disabled={busy} onClick={() => void open()}>{label}</button>
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
  </div>;
}

export function ChatInbox() {
  const api = useApi();
  const [threads, setThreads] = useState<Conversation[]>();
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const abort = new AbortController();
    let pending = false;
    async function load() {
      if (pending || document.visibilityState === "hidden") return;
      pending = true;
      try {
        const current = await api<Conversation[]>("/workspace/conversations", { signal: abort.signal });
        if (!abort.signal.aborted) {
          setThreads(current);
          setError("");
        }
      } catch (failure) {
        if (abort.signal.aborted) return;
        if (failure instanceof APIError && [401, 403].includes(failure.status)) setThreads(undefined);
        setError(failure instanceof Error ? failure.message : "Could not load chat.");
      } finally {
        pending = false;
      }
    }
    void load();
    const timer = window.setInterval(load, 5000);
    window.addEventListener("focus", load);
    return () => {
      abort.abort();
      window.clearInterval(timer);
      window.removeEventListener("focus", load);
    };
  }, [attempt]);

  return <>
    <h1>{tr("Chat")}</h1>
    {error && <div>
      <p className="error" role="alert">{labelFor(error)}</p>
      <button type="button" className="secondary" onClick={() => setAttempt((value) => value + 1)}>{tr("Try again")}</button>
    </div>}
    {threads?.length
      ? <ul className="records">{threads.map((thread) => <li key={thread.id}>
        <Link to={thread.id}>
          <strong>{thread.subject}</strong>
          <span className="muted">{thread.jobId ? `${tr("Job chat")} · ${thread.propertyName}` : tr("Property chat")}</span>
          {thread.unreadCount > 0 && <span>{thread.unreadCount.toLocaleString(locale())} {tr("unread")}</span>}
        </Link>
      </li>)}</ul>
      : threads ? <p className="muted">{tr("Open a property or job to start a conversation.")}</p>
        : !error && <p role="status" className="muted">{tr("Loading conversations…")}</p>}
  </>;
}

export function ChatDetails({ viewerId }: { viewerId: string }) {
  const { id } = useParams();
  const { state } = useLocation() as { state: { reference?: Reference } | null };
  const path = "/conversations/" + encodeURIComponent(id ?? "");
  return <>
    <Link className="back" to="/workspace/chat">{tr("Back to chat")}</Link>
    <RecordView<Conversation> key={id} path={path}>{(thread) =>
      <ChatThread thread={thread} viewerId={viewerId} initialReference={state?.reference} path={path} />
    }</RecordView>
  </>;
}

function referenceLabel({ kind, label }: Reference) {
  if (kind === "claim" || kind === "income") return labelFor(label);
  const suffix = " · Spending request";
  if (kind === "spending" && label.endsWith(suffix)) {
    return label.slice(0, -suffix.length) + " · " + tr("Spending request");
  }
  return label;
}

function referencePath(reference: Reference) {
  const id = encodeURIComponent(reference.id);
  switch (reference.kind) {
    case "job":
    case "service": return "/workspace/jobs/" + id;
    case "claim": return "/workspace/jobs/" + encodeURIComponent(reference.jobId ?? "") + "#claim-" + id;
    case "spending": return "/workspace/spending/" + id;
    case "income": return "/workspace/income/" + id;
  }
}

function mergeMessages(existing: Message[], incoming: Message[]) {
  return [...new Map([...existing, ...incoming].map((message) => [message.sequence, message])).values()]
    .sort((left, right) => left.sequence - right.sequence);
}

function ChatThread({ thread, viewerId, initialReference, path }: {
  thread: Conversation; viewerId: string; initialReference?: Reference; path: string;
}) {
  const api = useApi();
  const [page, setPage] = useState<Page>();
  const [reference, setReference] = useState(initialReference);
  const [draft, setDraft] = useState("");
  const [sending, setSending] = useState(false);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const [denied, setDenied] = useState(false);
  const [loadError, setLoadError] = useState("");
  const [sendError, setSendError] = useState("");
  const operation = useRef<{ payload: string; id: string }>(undefined);
  const inFlight = useRef(false);
  const list = useRef<HTMLOListElement>(null);
  const atEnd = useRef(true);
  const markThrough = useRef(0);
  const [lastVisible, setLastVisible] = useState(0);
  const [refresh, setRefresh] = useState(0);
  const latest = page?.messages.at(-1)?.sequence;

  useEffect(() => {
    const abort = new AbortController();
    let pending = false;
    async function load() {
      if (pending || document.visibilityState === "hidden") return;
      pending = true;
      try {
        const fetched = await api<Page>(path + "/messages", { signal: abort.signal });
        if (abort.signal.aborted) return;
        setPage((previous) => {
          if (!previous || !previous.messages.length) return fetched;
          const earliest = fetched.messages[0]?.sequence;
          if (fetched.hasEarlier && earliest && earliest > previous.messages.at(-1)!.sequence) return fetched;
          return { messages: mergeMessages(previous.messages, fetched.messages), hasEarlier: previous.hasEarlier };
        });
        setLoadError("");
      } catch (failure) {
        if (abort.signal.aborted) return;
        if (failure instanceof APIError && [401, 403, 404].includes(failure.status)) {
          setDenied(true);
          setPage(undefined);
          abort.abort();
        }
        setLoadError(failure instanceof Error ? failure.message : "Could not load chat. Try again.");
      } finally {
        pending = false;
      }
    }
    void load();
    const timer = window.setInterval(load, 5000);
    window.addEventListener("focus", load);
    return () => {
      abort.abort();
      window.clearInterval(timer);
      window.removeEventListener("focus", load);
    };
  }, [path, refresh]);

  useEffect(() => {
    if (atEnd.current && list.current) list.current.scrollTop = list.current.scrollHeight;
  }, [latest]);

  useEffect(() => {
    const container = list.current;
    if (!container || !page) return;
    function recordVisible(entries: IntersectionObserverEntry[]) {
      if (document.visibilityState !== "visible") return;
      for (const entry of entries) {
        if (entry.isIntersecting) {
          setLastVisible((previous) => Math.max(previous, Number((entry.target as HTMLElement).dataset.sequence)));
        }
      }
    }
    const observer = new IntersectionObserver(recordVisible);
    const targets = container.querySelectorAll("[data-sequence]");
    targets.forEach((target) => observer.observe(target));
    function observeAgain() {
      targets.forEach((target) => { observer.unobserve(target); observer.observe(target); });
    }
    document.addEventListener("visibilitychange", observeAgain);
    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", observeAgain);
    };
  }, [page]);

  useEffect(() => {
    if (lastVisible > markThrough.current && !denied) {
      const through = lastVisible;
      void api(path + "/read", { method: "PUT", body: { through } }).then(() => {
        markThrough.current = Math.max(markThrough.current, through);
      }).catch(() => { /* Refresh or a later visible message retries the read. */ });
    }
  }, [lastVisible, path, denied, page]);

  async function earlier() {
    const first = page?.messages[0];
    if (!first || loadingEarlier) return;
    setLoadingEarlier(true);
    setLoadError("");
    try {
      const previous = await api<Page>(path + "/messages?before=" + first.sequence);
      const height = list.current?.scrollHeight ?? 0;
      atEnd.current = false;
      setPage((current) => ({
        messages: mergeMessages(previous.messages, current?.messages ?? []),
        hasEarlier: previous.hasEarlier,
      }));
      window.requestAnimationFrame(() => { if (list.current) list.current.scrollTop += list.current.scrollHeight - height; });
    } catch (failure) {
      setLoadError(failure instanceof Error ? failure.message : "Could not load earlier messages.");
    } finally {
      setLoadingEarlier(false);
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inFlight.current || !draft.trim()) return;
    const body = {
      text: draft.trim(),
      reference: reference ? { kind: reference.kind, id: reference.id } : undefined,
    };
    operation.current = operationFor(operation.current, body);
    inFlight.current = true;
    setSending(true);
    setSendError("");
    try {
      const saved = await api<Message>(path + "/messages", {
        method: "POST", body: { ...body, operationId: operation.current.id },
      });
      atEnd.current = true;
      setPage((current) => ({
        messages: mergeMessages(current?.messages ?? [], [saved]),
        hasEarlier: current?.hasEarlier ?? false,
      }));
      setDraft("");
      setReference(undefined);
      operation.current = undefined;
    } catch (failure) {
      setSendError(failure instanceof Error ? failure.message : "Could not send your message. Try again.");
    } finally {
      inFlight.current = false;
      setSending(false);
    }
  }

  return <>
    <h1>{thread.subject}</h1>
    <p className="chat-scope muted">{thread.jobId ? `${tr("Job chat")} · ${thread.propertyName}` : tr("Property chat")}</p>
    {loadError && <p className="error" role="alert">{labelFor(loadError)} {!denied &&
      <button type="button" className="secondary" onClick={() => setRefresh((value) => value + 1)}>{tr("Try again")}</button>}
    </p>}
    {denied ? null : page ? <>
      {page.hasEarlier && <button type="button" className="secondary" disabled={loadingEarlier} onClick={() => void earlier()}>{tr("Load earlier messages")}</button>}
      {page.messages.length
        ? <ol className="chat-messages" ref={list} aria-label={tr("Messages")} onScroll={(event) => {
          const target = event.currentTarget;
          atEnd.current = target.scrollHeight - target.clientHeight - target.scrollTop < 36;
        }}>{page.messages.map((message) => <li key={message.id} data-sequence={message.sequence}
          className={message.authorId === viewerId ? "chat-own-message" : undefined}>
          <div className="chat-message-meta"><strong>{message.author}</strong>
            <time dateTime={message.createdAt}>{scheduleDate(message.createdAt)}</time></div>
          <p>{message.text}</p>
          {message.reference && <Link to={referencePath(message.reference)}>{referenceLabel(message.reference)}</Link>}
        </li>)}</ol>
        : <p className="muted">{tr("Send the first message.")}</p>}
      <form className="task-form chat-composer" onSubmit={(event) => void submit(event)}>
        {reference && <div className="chat-composer-reference">
          <Link to={referencePath(reference)}>{referenceLabel(reference)}</Link>
          <button type="button" className="secondary" disabled={sending} onClick={() => setReference(undefined)}>{tr("Remove reference")}</button>
        </div>}
        <label>{tr("Message")}<textarea rows={3} maxLength={4000} value={draft} disabled={sending}
          onChange={(event) => setDraft(event.target.value)} /></label>
        {sendError && <p className="error" role="alert">{labelFor(sendError)}</p>}
        <button disabled={sending || !draft.trim()}>{sending ? tr("Sending…") : tr("Send message")}</button>
      </form>
    </> : !loadError && <p role="status" className="muted">{tr("Loading messages…")}</p>}
  </>;
}

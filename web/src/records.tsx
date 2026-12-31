import { tr, labelFor } from "./i18n";
import { useEffect, useState, type ReactNode } from "react";
import { useApi, APIError } from "./api";

type Result<T> = { value?: T; error?: string; denied?: boolean };

export function RecordView<T>({ path, children, loading }: { path: string; children: (value: T) => ReactNode; loading?: ReactNode }) {
  const api = useApi();
  const [state, setState] = useState<Result<T>>({});
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const abort = new AbortController();
    setState({});
    api<T>(path, { signal: abort.signal }).then(
      (value) => setState({ value }),
      (error) => {
        if (!abort.signal.aborted) setState({
          error: error instanceof Error ? error.message : "Something went wrong. Try again.",
          denied: error instanceof APIError && [401, 404].includes(error.status),
        });
      },
    );
    return () => abort.abort();
  }, [path, attempt]);

  if (state.error) return <div>
    <p role="alert" className="error">{labelFor(state.error)}</p>
    {!state.denied && <button onClick={() => setAttempt(attempt + 1)}>{tr("Try again")}</button>}
  </div>;
  if (state.value === undefined) return loading ?? <p role="status" className="muted">{tr("Loading…")}</p>;
  return children(state.value);
}

import { tr } from "./i18n";
import { useEffect, useState, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { useApi } from "./api";

type Notice = {
  connection: string; property: string; unitId: string; unit: string; synthetic: boolean;
  open: number; unacknowledged: number;
};

export function BookingAlerts({ loading }: { loading: ReactNode }) {
  const api = useApi();
  const [notices, set] = useState<Notice[] | null>();
  useEffect(() => {
    const request = new AbortController();
    let timer: number;
    async function load() {
      try {
        const result = await api<Notice[]>("/booking/alerts", { signal: request.signal });
        if (!request.signal.aborted) set(result);
      } catch {
        if (!request.signal.aborted) set(null);
      }
      if (!request.signal.aborted) timer = window.setTimeout(load, 30000);
    }
    void load();
    return () => { request.abort(); clearTimeout(timer); };
  }, [api]);
  if (notices === undefined) return loading;
  if (!notices) return <p className="error">{tr("Booking alerts unavailable. Retrying shortly.")}</p>;
  if (!notices.length) return null;
  return <aside aria-label={tr("Booking alerts")} aria-live="polite" className="booking-alerts">
    {notices.map(n => <p key={n.unitId}>
      <strong className={n.open ? "error" : ""}>{n.open ? n.unacknowledged ? tr("Booking alert") : tr("Review in progress") : tr("Booking sync recovered")}</strong>
      {" · "}<Link to={"/workspace/properties/booking-accounts?account=" + n.connection + "#unit-" + n.unitId}>
        {n.property} · {n.unit}</Link>{n.synthetic && " " + tr("· Synthetic")}
      {n.open > 0 && " · " + n.open + " " + tr("open · Admin approval required")}
    </p>)}
  </aside>;
}

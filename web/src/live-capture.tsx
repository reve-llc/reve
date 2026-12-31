import { tr, labelFor } from "./i18n";
import { useEffect, useRef, useState } from "react";
import type { EvidenceKind } from "./api";

type Take = { file: File; url: string; id: string };

export function LiveCapture({ kind, busy, onUse }: {
  kind: EvidenceKind;
  busy: boolean;
  onUse: (file: File, id: string) => Promise<boolean> | boolean;
}) {
  const [open, setOpen] = useState(false);
  const [ready, setReady] = useState(false);
  const [saving, setSaving] = useState(false);
  const [recording, setRecording] = useState(false);
  const [error, setError] = useState("");
  const [take, setTake] = useState<Take>();
  const preview = useRef<HTMLVideoElement>(null);
  const recorder = useRef<MediaRecorder | null>(null);
  const stream = useRef<MediaStream | null>(null);
  const timer = useRef<number | undefined>(undefined);
  const photo = kind === "photo";

  useEffect(() => () => { if (take) URL.revokeObjectURL(take.url); }, [take]);

  useEffect(() => {
    if (!open) return;
    let active = true;
    function stop() {
      window.clearTimeout(timer.current);
      if (recorder.current) {
        recorder.current.onstop = null;
        if (recorder.current.state !== "inactive") recorder.current.stop();
        recorder.current = null;
      }
      stream.current?.getTracks().forEach(track => track.stop());
      stream.current = null;
    }
    async function start() {
      try {
        const media = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: { ideal: "environment" }, width: { ideal: 1280 } }, audio: false,
        });
        if (!active || !preview.current) {
          media.getTracks().forEach(track => track.stop());
          return;
        }
        stream.current = media;
        preview.current.srcObject = media;
        await preview.current.play();
        if (active) setReady(true);
      } catch {
        if (!active) return;
        setOpen(false);
        setError("Camera unavailable. Use HTTPS or localhost, allow camera access and try again.");
      }
    }
    void start();
    return () => { active = false; stop(); };
  }, [open]);

  function end() {
    setOpen(false);
    setRecording(false);
    setSaving(false);
    setReady(false);
  }

  function review(blob: Blob | null) {
    end();
    if (!blob?.size || blob.size > 32 * 1024 * 1024) {
      setError("Could not save this capture. Try again with a shorter take.");
      return;
    }
    const extension = photo ? "jpg" : blob.type.startsWith("video/mp4") ? "mp4" : "webm";
    const file = new File([blob], "capture." + extension, { type: blob.type });
    setTake({ file, url: URL.createObjectURL(file), id: crypto.randomUUID() });
  }

  function capture() {
    const video = preview.current;
    if (!video || !stream.current) return;
    try {
      if (photo) {
        const canvas = document.createElement("canvas");
        canvas.width = video.videoWidth;
        canvas.height = video.videoHeight;
        canvas.getContext("2d")!.drawImage(video, 0, 0);
        setSaving(true);
        const current = stream.current;
        canvas.toBlob(blob => { if (stream.current === current) review(blob); }, "image/jpeg", 0.92);
      } else if (recording) {
        setSaving(true);
        recorder.current?.stop();
      } else {
        const mimeType = ["video/mp4", "video/webm"].find(type => MediaRecorder.isTypeSupported(type));
        if (!mimeType) throw new Error();
        const next = new MediaRecorder(stream.current, { mimeType, videoBitsPerSecond: 4_000_000 });
        const chunks: Blob[] = [];
        next.ondataavailable = event => chunks.push(event.data);
        next.onstop = () => review(new Blob(chunks, { type: mimeType }));
        next.onerror = () => { next.onstop = null; end(); setError("Recording failed. Try again."); };
        recorder.current = next;
        next.start();
        setRecording(true);
        timer.current = window.setTimeout(() => {
          if (next.state === "recording") { setSaving(true); next.stop(); }
        }, 20_000);
      }
    } catch {
      end();
      setError(photo ? "Cannot capture a photo on this device. Try another camera." : "Cannot record a video on this device. Try another camera.");
    }
  }

  return <div className="live-capture">
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    {!open && !take && <button type="button" disabled={busy} onClick={() => {
      setError(""); setOpen(true);
    }}>{photo ? tr("Take photo") : tr("Record video")}</button>}
    {open && <>
      <video ref={preview} muted playsInline aria-label={tr("Live camera")} />
      {recording && <p role="status">{tr("Recording · 20 seconds maximum · No sound")}</p>}
      <div className="work-actions">
        <button type="button" onClick={capture} disabled={busy || saving || !ready}>
          {!ready ? tr("Opening camera…") : photo ? tr("Take photo") : recording ? tr("Stop recording") : tr("Start recording")}
        </button>
        <button type="button" className="secondary" onClick={end}>{tr("Cancel")}</button>
      </div>
    </>}
    {take && <>
      {photo ? <img src={take.url} alt={tr("Your photo")} /> : <video src={take.url} playsInline controls aria-label={tr("Your recording")} />}
      <div className="work-actions">
        <button type="button" disabled={busy || saving} onClick={async () => {
          setSaving(true);
          try { if (await onUse(take.file, take.id)) setTake(undefined); }
          finally { setSaving(false); }
        }}>{tr("Use")} {labelFor(kind)}</button>
        <button type="button" className="secondary" disabled={busy || saving} onClick={() => {
          setTake(undefined); setOpen(true);
        }}>{tr("Retake")}</button>
      </div>
    </>}
  </div>;
}

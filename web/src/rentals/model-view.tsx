import { tr } from "../i18n";
import { useEffect, useRef, useState } from "react";
import { Icon } from "./dusk";
import type { OrbitControls } from "three/addons/controls/OrbitControls.js";

export function ModelView({ name, url }: { name: string; url: string }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [controls, setControls] = useState<OrbitControls>();
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    const element = canvas.current!;
    function fail() {
      if (signal.aborted) return;
      controller.abort();
      setControls(undefined);
      setFailed(true);
    }
    element.addEventListener("webglcontextlost", fail, { signal });
    import("./property-model").then(({ openModel }) => {
      if (!signal.aborted) return openModel(element, url, signal);
    }).then(view => {
      if (view && !signal.aborted) setControls(view);
    }).catch(fail);
    return () => controller.abort();
  }, [url, attempt]);

  return <>
    <div className="model-stage">
      <canvas key={attempt} ref={canvas} aria-label={tr("3D view of {{name}}", { name })} />
      {!controls && <div role="status">
        {failed ? <>
          <span>{tr("Couldn’t display this 3D view. You can still browse the photos.")}</span>
          <button type="button" className="filter" onClick={() => {
            setFailed(false);
            setAttempt(n => n + 1);
          }}>{tr("Try again")}</button>
        </> : tr("Loading 3D view…")}
      </div>}
    </div>
    {controls && <div className="model-tools">
      <span>{tr("Drag to rotate · Scroll or pinch to zoom")}</span>
      <div>
        <button className="circle" type="button" aria-label={tr("Rotate left")} onClick={() => controls.rotateLeft(Math.PI / 8)}><Icon name="left" /></button>
        <button className="circle" type="button" aria-label={tr("Rotate right")} onClick={() => controls.rotateLeft(-Math.PI / 8)}><Icon name="right" /></button>
        <button className="circle" type="button" aria-label={tr("Zoom out")} onClick={() => controls.dollyOut(0.8)}><Icon name="minus" /></button>
        <button className="circle" type="button" aria-label={tr("Zoom in")} onClick={() => controls.dollyIn(0.8)}><Icon name="plus" /></button>
        <button className="clear" type="button" onClick={() => controls.reset()}>{tr("Reset view")}</button>
      </div>
    </div>}
  </>;
}

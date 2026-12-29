import { useEffect, useRef, useState } from "react";

const initial = { scale: 1, x: 0, y: 0 };
const maximum = 5;

export function useWheelZoom(fit: "contain" | "cover") {
  const image = useRef<HTMLImageElement>(null);
  const [{ scale, x, y }, setView] = useState(initial);
  const zoomed = scale > 1;
  const atMaximum = scale === maximum;

  useEffect(() => {
    const img = image.current!;
    const frame = img.parentElement!;

    function zoom(event: WheelEvent) {
      if (event.ctrlKey || event.metaKey || !event.deltaY || !img.naturalWidth) return;
      // Let the page scroll at either zoom limit.
      if (event.deltaY > 0 ? !zoomed : atMaximum) return;
      event.preventDefault();
      const { left, top, width, height } = frame.getBoundingClientRect();
      const unit = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? 32 :
        event.deltaMode === WheelEvent.DOM_DELTA_PAGE ? height : 1;
      const factor = Math.exp(-event.deltaY * unit / 500);
      const px = event.clientX - left - width / 2;
      const py = event.clientY - top - height / 2;

      // Exclude the empty margins around a contained photo. A cropped map
      // already fills the frame, so its visible edges are the bounds.
      const ratio = Math.min(width / img.naturalWidth, height / img.naturalHeight);
      const w = fit === "contain" ? img.naturalWidth * ratio : width;
      const h = fit === "contain" ? img.naturalHeight * ratio : height;

      setView(({ scale, x, y }) => {
        const next = Math.min(maximum, Math.max(1, scale * factor));
        if (next === 1) return initial;
        // Scale the distance from the pointer to the image center.
        function offset(current: number, pointer: number, size: number) {
          const limit = size * (next - 1) / 2;
          return Math.max(-limit, Math.min(limit, pointer + (current - pointer) * next / scale));
        }
        return { scale: next, x: offset(x, px, w), y: offset(y, py, h) };
      });
    }

    function reset() { setView(initial); }
    frame.addEventListener("wheel", zoom, { passive: false });
    window.addEventListener("resize", reset);
    return () => {
      frame.removeEventListener("wheel", zoom);
      window.removeEventListener("resize", reset);
    };
  }, [fit, zoomed, atMaximum]);

  const translate = zoomed ? `${x}px ${y}px` : undefined;
  const style = { translate, scale: zoomed ? scale : undefined };
  function toggle() {
    setView(zoomed ? initial : { ...initial, scale: 1.6 });
  }
  return { image, style, translate, zoomed, toggle };
}

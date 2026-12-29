import { lazy, Suspense, type ComponentType } from "react";

export function lazyPage<P extends object = {}>(label: string, load: () => Promise<ComponentType<P>>) {
  const Page = lazy<ComponentType<P>>(() => load().then(
    component => ({ default: component }),
    () => ({ default: () => <p role="alert">{label} could not load. <a href={window.location.href}>Reload this page</a></p> }),
  ));
  return function PageBoundary(props: P) {
    return <Suspense fallback={<p role="status">Loading {label}…</p>}><Page {...props} /></Suspense>;
  };
}

import { labelFor, tr } from "./i18n";
import { lazy, Suspense, type ComponentType } from "react";

export function lazyComponent<P extends object = {}>(label: string, load: () => Promise<ComponentType<P>>) {
  return lazy<ComponentType<P>>(() => load().then(
    component => ({ default: component }),
    () => ({ default: () => <p role="alert">{labelFor(label)} {tr("could not load.")} <a href={window.location.href}>{tr("Reload this page")}</a></p> }),
  ));
}

export function lazyPage<P extends object = {}>(label: string, load: () => Promise<ComponentType<P>>) {
  const Page = lazyComponent(label, load);
  return function PageBoundary(props: P) {
    return <Suspense fallback={<p role="status">{tr("Loading")} {labelFor(label)}…</p>}><Page {...props} /></Suspense>;
  };
}

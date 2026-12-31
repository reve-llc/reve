import { tr } from "./i18n";
import type { SupplyItem } from "./api";

export type SupplyRow = Omit<SupplyItem, "quantity"> & { quantity: string };

export function SupplyRows({ rows, setRows, storage = false }: {
  rows: SupplyRow[]; setRows: (rows: SupplyRow[]) => void; storage?: boolean;
}) {
  function update(index: number, field: keyof SupplyRow, value: string) {
    setRows(rows.map((row, i) => index === i ? { ...row, [field]: value } : row));
  }

  return <>
    {rows.map((row, index) => <fieldset key={index}>
      <legend>{tr("Supply item")} {index + 1}</legend>
      <label>{tr("Item name")}<input required maxLength={120} value={row.name}
        onChange={(event) => update(index, "name", event.currentTarget.value)} /></label>
      {storage && <label>{tr("Storage location")}<input required maxLength={160} value={row.storageLocation ?? ""}
        onChange={(event) => update(index, "storageLocation", event.currentTarget.value)} /></label>}
      <label>{storage ? tr("Required quantity") : tr("Quantity")}<input type="number" min={1} max={10000} required value={row.quantity}
        onChange={(event) => update(index, "quantity", event.currentTarget.value)} /></label>
      {(storage || rows.length > 1) && <button type="button" className="secondary"
        aria-label={`${tr("Remove")} · ${tr("Supply item")} ${index + 1}`}
        onClick={() => setRows(rows.filter((_, i) => i !== index))}>{tr("Remove item")}</button>}
    </fieldset>)}
    <button type="button" className="secondary" disabled={rows.length >= 32}
      onClick={() => setRows([...rows, { name: "", quantity: "1" }])}>{tr("Add supply item")}</button>
  </>;
}

export function supplyItems(rows: SupplyRow[]): SupplyItem[] {
  return rows.map((row) => ({ ...row, quantity: Number(row.quantity) }));
}

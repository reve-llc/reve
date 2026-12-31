import { labelFor, tr } from "./i18n";
export type ServiceDirectory = {
  properties: { id: string; name: string; units: { id: string; name: string }[] }[];
  connections: { id: string; mode: string; account: { channel: string; externalId: string };
    listings: { propertyId: string; unitId: string; state: string; listingId: string; externalUnitId: string;
      mappingId: string; guestService?: string[] }[] }[];
};

export function serviceUnits(directory: ServiceDirectory, operation: "claim.read" | "review.read", mapping: string | null) {
  return directory.connections.flatMap(c => c.listings.flatMap(l => {
    if (l.state !== "confirmed" || mapping && l.mappingId !== mapping) return [];
    const external = c.mode === "production" && c.account.channel !== "direct";
    if (external && !l.guestService?.includes(operation)) return [];
    if (operation === "review.read" && c.mode === "production" && !external) return [];
    const p = directory.properties.find(p => p.id === l.propertyId);
    return [{ connectionId: c.id, propertyId: l.propertyId, unitId: l.unitId, mappingId: external ? l.mappingId : undefined,
      name: [p?.name, p?.units.find(u => u.id === l.unitId)?.name, c.account.channel, c.account.externalId,
        l.listingId + " / " + l.externalUnitId, labelFor(c.mode)].join(" · ") }];
  }));
}

export function ChannelReceipt({review = false}: {review?: boolean}) {
  return <>
    <label>{tr("Confirm listing ID")}<input name="listing" required maxLength={160}/></label>
    <label>{tr("Confirm room or rental unit ID")}<input name="room" required maxLength={160}/></label>
    <label>{review ? tr("Confirm review ID") : tr("Channel case ID")}<input name="externalId" required maxLength={160}/></label>
    <label>{tr("Channel receipt reference")}<input name="receipt" required maxLength={160}/></label>
  </>;
}

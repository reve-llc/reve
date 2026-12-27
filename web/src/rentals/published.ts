import { useEffect, useState } from "react";
import { api } from "../api";
import { listings } from "./catalog";
import { problem } from "./direct";

type Publication = { fields: Record<string, string>; photos: string[] };
type Home = {
  id: string;
  name: string;
  location: string;
  guests: number;
  image: string;
  description: string;
  bedrooms: number;
  baths: number;
  amenities: string[];
  prices: { nightly?: number; monthly?: number; sale?: number };
  photos?: string[];
  policies?: string;
  currency?: string;
};

function publicHomes(data: Record<string, Publication | null>) {
  const homes: Home[] = listings.filter((l) => !(l.id in data));
  for (const [id, entry] of Object.entries(data)) {
    if (!entry) continue;
    const { fields: f, photos } = entry;
    const pilot = listings.find((l) => l.id === id);
    const images = photos.map((photo) => (photo === id && pilot ? pilot.image : "/api/v1/direct/photos/" + photo));
    homes.push({
      id,
      name: f.title,
      description: f.description,
      location: f.location,
      guests: Number(f.capacity),
      policies: f.policies,
      amenities: f.amenities
        .split(",")
        .map((a) => a.trim())
        .filter(Boolean),
      image: images[0],
      photos: images,
      bedrooms: pilot?.bedrooms ?? 0,
      baths: pilot?.baths ?? 0,
      prices: { nightly: Number(f.nightly) },
      currency: f.currency,
    });
  }
  return homes;
}

export function usePublicHomes(section: string): { homes: Home[]; loading?: boolean; error?: string } {
  const [data, set] = useState<{ homes: Home[]; error?: string }>();
  useEffect(() => {
    if (section !== "stays") return;
    const controller = new AbortController();
    set(undefined);
    api<Record<string, Publication | null>>("/direct/listings", { signal: controller.signal })
      .then((value) => set({ homes: publicHomes(value) }))
      .catch((e) => {
        if (!controller.signal.aborted) set({ homes: [], error: problem(e) });
      });
    return () => controller.abort();
  }, [section]);
  return section === "stays" ? (data ?? { homes: [], loading: true }) : { homes: listings };
}

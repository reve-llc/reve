import palma from "./listing-palma-720.avif";
import mare from "./listing-mare-720.avif";
import jacaranda from "./listing-jacaranda-720.avif";
import terrazas from "./interior-720.avif";
import jardin from "./house-720.avif";
import vista from "./land-720.avif";

// Public demo catalog. Keep private addresses, records, and access instructions out of this file.
export const listings = [
  {
    id: "palma", name: "Villa Palma", location: "Las Terrenas", image: palma,
    prices: { nightly: 475, sale: 845000 },
    guests: 8, bedrooms: 4, baths: 4, area: 340,
    description: "Slow mornings on the terrace. Afternoons by your own pool. A spacious tropical home with room for everyone to find their favourite corner.",
    amenities: ["Private pool", "Walk to the beach", "Outdoor dining", "Air conditioning"],
  },
  {
    id: "mare", name: "Casa Maré", location: "Cabarete", image: mare,
    prices: { nightly: 325, monthly: 2400 },
    guests: 6, bedrooms: 3, baths: 2, area: 145,
    description: "A light-filled coastal apartment made for days that move at your pace. Settle into the terrace, open the doors, and let the sea breeze in.",
    amenities: ["Ocean-view terrace", "Dedicated workspace", "Fully furnished", "Air conditioning"],
  },
  {
    id: "jacaranda", name: "Villa Jacaranda", location: "Samaná", image: jacaranda,
    prices: { nightly: 625 },
    guests: 10, bedrooms: 5, baths: 5, area: 410,
    description: "A garden hideaway framed by palms and bougainvillea. Gather around the pool, share long lunches, and make a little more time for the people you came with.",
    amenities: ["Private pool", "Tropical garden", "Outdoor dining", "Five suites"],
  },
  {
    id: "terrazas", name: "Las Terrazas", location: "Punta Cana", image: terrazas,
    prices: { monthly: 1800, sale: 285000 },
    guests: 4, bedrooms: 2, baths: 2, area: 112,
    description: "A bright, practical base for a longer chapter in the Dominican Republic. Comfortable living spaces, a private balcony, and room for everyday life.",
    amenities: ["Fully furnished", "Workspace", "Shared pool", "Private balcony"],
  },
  {
    id: "jardin", name: "Casa del Jardín", location: "Las Terrenas", image: jardin,
    prices: { monthly: 2900, sale: 495000 },
    guests: 6, bedrooms: 3, baths: 3, area: 220,
    description: "A considered home with generous indoor and outdoor spaces. Put down roots, get to know the neighbourhood, and find your own daily rhythm.",
    amenities: ["Private garden", "Covered terrace", "Parking", "Three bedrooms"],
  },
  {
    id: "vista", name: "Vista Norte", location: "Samaná", image: vista,
    prices: { sale: 195000 },
    guests: 0, bedrooms: 0, baths: 0, area: 1800,
    description: "An illustrative land opportunity for a future project. Ask for a site visit and property documentation before considering any purchase.",
    amenities: ["1,800 m² plot", "Natural surroundings", "View potential", "Inquiry for site details"],
  },
];

export type Listing = (typeof listings)[number];

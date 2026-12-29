import properties from "./src/rentals/portfolio.json";
import { covers } from "./src/rentals/portfolio";

// Only the collection covers need card sizes. Importing the entire portfolio
// at each width would generate hundreds of unused images and ship their URLs.
export function portfolioCards() {
  const id = "virtual:portfolio-cards";
  return {
    name: "portfolio-cards",
    resolveId(source) {
      if (source === id) return "\0" + id;
    },
    load(source) {
      if (source !== "\0" + id) return;
      const imports = properties.map(({ code }) => {
        const number = String(covers[code] ?? 1).padStart(2, "0");
        return `import card${code} from "/src/rentals/portfolio/${code}-${number}.webp?w=480;800&format=avif&quality=56&as=srcset";`;
      });
      const cards = properties.map(({ code }) => `${code}: card${code}`);
      return imports.join("\n") + "\nexport default {" + cards.join(",") + "};";
    },
  };
}

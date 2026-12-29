declare module "virtual:portfolio-cards" {
  const sources: Record<number, string>;
  export default sources;
}

declare module "virtual:gallery-photos" {
  const sources: Partial<Record<string, string>>;
  export default sources;
}

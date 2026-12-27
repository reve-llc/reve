export async function encodeGuestFile(file: FormDataEntryValue | null) {
  if (!(file instanceof File) || !file.size) return undefined;
  if (file.size > 1024 * 1024) throw new Error("Choose a file up to 1 MiB.");
  const bytes = new Uint8Array(await file.arrayBuffer());
  let binary = "";
  for (let i = 0; i < bytes.length; i += 8192) binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return btoa(binary);
}

import fs from "node:fs";
// Assert each hook exists exactly once in the pinned legacy bundle.
export function instrument(source) {
  function hook(from, to) {
    if (source.split(from).length !== 2)
      throw Error("Missing walkthrough hook " + from);
    source = source.replace(from, () => to);
  }
  hook(
    "let Vt=ug(n,t),ft=!0;",
    `let Vt=ug(n,t),ft=!0;
 const inspection=await inspect(n,s,r,l,a,L,I,m);
 let lighting=inspection.initial.lighting;`,
  );
  hook(
    "{light(W){Mt=",
    `{pixels:inspection.pixels,update(state){
 inspection.apply(state); lighting=state.lighting;this.light(0)
 },light(W){Mt=`,
  );
  hook(
    's.rotation.set(Ue,-R,0,"YXZ")',
    's.rotation.set(Ue,-R,arguments[7]||0,"YXZ")',
  );
  hook(
    "n.shadowMap.needsUpdate=de,Vt.run",
    "n.toneMappingExposure*=lighting.exposure,n.shadowMap.needsUpdate=de,Vt.run",
  );
  hook(
    "S.intensity=ve?.39:Pe?1.178:1.176",
    "h.intensity*=lighting.sun,S.intensity=(ve?.39:Pe?1.178:1.176)*lighting.sky",
  );
  const palette = source.split("var hl=")[1].split(",dg=new xs")[0];
  fs.writeFileSync(
    "../dist/materials.json",
    JSON.stringify(Function("return (" + palette + ")")()),
  );
  return source + "\n" + fs.readFileSync("inspection.js", "utf8");
}

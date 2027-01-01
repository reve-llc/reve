import * as T from "three";
import { Reflector } from "./Reflector.js";
import { paisleyMap } from "./upholstery.js";

// Albedo / normal map, repeats per metre, roughness, normal strength and grain.
const recipes = {
  floor: ["wood_floor", 0.33, 0.4, 0.39, 1],
  tile: ["concrete_tiles", 0.38, 0.72, 0.48, 0.4],
  grass: ["grass_ground", 0.25, 0.91, 0.55, 1],
  slate: ["grey_roof_tiles_02", 0.45, 0.83, 0.65, 1],
  timber: ["fine_grained_wood", 0.95, 0.51, 0.38, 0.54],
  linen: ["rough_linen", 2.65, 0.91, 0.7, 0.91],
  velvet: ["ribbed_corduroy", 1.6, 0.92, 0.42, 0.29],
  cane: ["rough_linen", 1.7, 0.78, 1.1, 0.95],
  plaster: ["white_stucco", 0.55, 0.86, 0.26, 0.14],
  paint: ["white_stucco", 0.7, 0.76, 0.12, 0.06],
  ceiling: ["white_stucco", 0.8, 0.8, 0.15, 0.1],
  stone: ["marble_01", 0.7, 0.32, 0.09, 0.48],
  marble: ["marble_01", 0.58, 0.4, 0.17, 0.6],
  bathTile: ["concrete_tiles", 0.48, 0.43, 0.17, 0.14],
};
function waterTexture() {
  const data = new Uint8Array(256 * 256 * 4);
  for (let i = 0; i < 256 * 256; i++) {
    const x = ((i % 256) * Math.PI) / 128,
      y = (Math.floor(i / 256) * Math.PI) / 128;
    const wave =
      Math.sin(7 * x + 3 * y + Math.sin(2 * y) * 3) +
      Math.sin(9 * y + 2 * x + Math.cos(x) * 2);
    const a = wave + Math.sin(13 * y - 5 * x + wave * 0.9);
    const b = wave + Math.sin(19 * x + 3 * y + wave);
    data.set([128 + a * 13, 128 + b * 12, 250, 255], i * 4);
  }
  const map = new T.DataTexture(data, 256, 256);
  map.magFilter = T.LinearFilter;
  map.minFilter = T.LinearMipmapLinearFilter;
  map.generateMipmaps = true;
  map.wrapS = map.wrapT = T.RepeatWrapping;
  map.repeat.set(2, 4);
  map.needsUpdate = true;
  return map;
}
async function surfaces(names, textures, variant, lighting, traced) {
  const loader = new T.TextureLoader(),
    materials = {};
  const raw = variant === "geometry";
  const get = async (name, repeat) => {
    const map =
      textures[name]?.clone() || (await loader.loadAsync(name + ".webp"));
    map.wrapS = map.wrapT = T.RepeatWrapping;
    map.colorSpace = T.NoColorSpace;
    map.repeat.setScalar(repeat);
    map.anisotropy = 4;
    map.needsUpdate = true;
    return map;
  };
  await Promise.all(
    [...names].map(async (finish) => {
      const opts = { vertexColors: true, side: T.DoubleSide, roughness: 0.75 };
      const recipe = recipes[finish];
      let grain = 0;
      if (recipe && !raw) {
        const [name, scale, roughness, strength, amount] = recipe;
        [opts.map, opts.normalMap] = await Promise.all([
          get(name, scale),
          get(name + "_n", scale),
        ]);
        opts.normalScale = new T.Vector2(strength, strength);
        opts.roughness = roughness;
        if (finish === "floor") {
          opts.roughnessMap = await get(name + "_r", scale);
          opts.roughness = 0.64;
        }
        grain = amount;
        if (["floor", "grass", "slate"].includes(finish))
          opts.map.colorSpace = T.SRGBColorSpace;
      }
      if (finish === "paisley" && !raw) opts.map = paisleyMap();
      if (finish.startsWith("art")) opts.map = textures[finish.slice(3)];
      if (finish === "metal")
        Object.assign(opts, { metalness: 0.52, roughness: 0.33 });
      if (finish === "steel")
        Object.assign(opts, { metalness: 0.8, roughness: 0.19 });
      if (finish === "ceramic" || finish === "plastic") opts.roughness = 0.26;
      if (finish === "leather") opts.roughness = 0.52;
      if (finish === "screen")
        Object.assign(opts, { roughness: 0.16, metalness: 0.22 });
      if (finish === "water")
        Object.assign(opts, {
          roughness: 0.12,
          metalness: 0.18,
          normalMap: waterTexture(),
        });
      if (finish === "sheer")
        Object.assign(opts, { emissive: 0xfff3dc, emissiveIntensity: 0.67 });
      if (finish === "frost")
        Object.assign(opts, { emissive: 0xfff9f0, emissiveIntensity: 0.8 });
      if (finish === "glass" || finish === "sheer")
        Object.assign(opts, {
          transparent: true,
          depthWrite: false,
          roughness: finish === "glass" ? 0.08 : 0.85,
          opacity: finish === "glass" ? 0.115 : 0.79,
        });
      const material = new T.MeshStandardMaterial(opts);
      material.forceSinglePass = true;
      material.customProgramCacheKey = () => finish + variant;
      material.onBeforeCompile = (s) => {
        s.uniforms.bakedGain = lighting;
        s.vertexShader =
          "attribute vec3 lightProbe; varying vec3 probe; varying vec3 worldPoint;\n" +
          s.vertexShader.replace(
            "#include <color_vertex>",
            "#include <color_vertex>\nvColor.rgb *= vColor.rgb;probe=lightProbe;worldPoint=(modelMatrix*vec4(position,1.)).xyz;",
          );
        s.fragmentShader =
          `varying vec3 worldPoint;
    float skylight(vec3 opening, vec3 surfaceNormal, float spread){
      vec3 delta=opening-worldPoint;
      float r=dot(delta,delta);
      return (.22+max(0.,dot(surfaceNormal,normalize(delta))))*spread/(r+spread);
    }
    ` +
          "uniform vec3 bakedGain; varying vec3 probe;\n" +
          s.fragmentShader;
        if (traced) {
          s.vertexShader =
            "attribute vec3 indirect; varying vec3 transport;\n" +
            s.vertexShader.replace(
              "probe=lightProbe;",
              "probe=lightProbe;transport=4.*indirect*indirect;",
            );
          s.fragmentShader = "varying vec3 transport;\n" + s.fragmentShader;
        }
        if (finish === "bathTile" || finish === "marble") {
          s.fragmentShader = s.fragmentShader.replace(
            "#include <alphatest_fragment>",
            `
        vec2 grid=fract(worldPoint.yx*vec2(${finish === "bathTile" ? 12 : 1.6},1.4)+vec2(0.,1.4*worldPoint.z));
        vec2 lines=smoothstep(vec2(0.),fwidth(grid)*.4+vec2(.006),min(grid,1.-grid));
        diffuseColor.rgb*=.88+.12*min(lines.x,lines.y);`,
          );
        }
        if (grain > 0 && opts.map.colorSpace === T.NoColorSpace)
          s.fragmentShader = s.fragmentShader.replace(
            "#include <map_fragment>",
            `
       vec3 surfaceColor=texture2D(map,vMapUv).rgb;
       diffuseColor.rgb*=max(vec3(.2),vec3(1.)+(surfaceColor-.65)*${grain.toFixed(3)});`,
          );
        if (finish === "water")
          s.fragmentShader = s.fragmentShader.replace(
            "#include <alphatest_fragment>",
            `
         float ripple=sin(30.*worldPoint.z+6.*sin(4.*worldPoint.x))+sin(42.*worldPoint.x+4.*cos(15.*worldPoint.z));
         diffuseColor.rgb*=.85+.15*ripple;`,
          );
        if (variant !== "geometry" && variant !== "materials")
          s.fragmentShader = s.fragmentShader.replace(
            "#include <aomap_fragment>",
            `
       float occlusion = clamp(.06+.94*probe.r, .06,1.);
       float outdoor=1.-smoothstep(5.8,6.15,worldPoint.x);
       outdoor=max(outdoor,smoothstep(15.4,15.8,worldPoint.x));
       float bath=smoothstep(10.15,10.54,worldPoint.x)*smoothstep(7.3,8.1,abs(worldPoint.z));
       float master=1.-smoothstep(-7.3,-6.9,worldPoint.z);
       float porch=smoothstep(12.96,13.15,worldPoint.x)*(1.-smoothstep(2.1,3.1,abs(worldPoint.z-1.4)));
       float laundry=smoothstep(13.,13.25,worldPoint.x)*smoothstep(4.6,4.8,worldPoint.z);
       float exposure=mix(1.,.61,outdoor*(1.-laundry))*(1.-.35*porch);
       float wet=max(bath,.38*master);
       exposure*=1.+wet*.43;
       vec3 incoming = vec3(1.,.968,.935)*bakedGain.x*occlusion
            + vec3(.92,.972,1.)*bakedGain.y*probe.g
            + vec3(1.,.94,.865)*bakedGain.z*probe.b;
       vec3 n=inverseTransformDirection(normal,viewMatrix);
       float apertures=0.;
       if(worldPoint.x>5.92 && worldPoint.x<17.1 && worldPoint.z> -11.5 && worldPoint.z<12.){
         if(worldPoint.x<10.55){
           apertures+=skylight(vec3(6.,1.6,-9.48),n,3.5)+skylight(vec3(6.,1.6,-3.5),n,1.6)
                    +skylight(vec3(6.,1.6,2.52),n,2.8)+skylight(vec3(6.,1.6,6.42),n,3.8)
                    +skylight(vec3(6.,1.6,10.14),n,2.5);
         }
         apertures+=skylight(vec3(13.,1.6,1.4),n,2.);
         if(worldPoint.x>10.2){
           apertures+=skylight(vec3(13.,1.7,-10.42),n,2.8)+skylight(vec3(11.8,1.6,11.95),n,3.)
                    +skylight(vec3(14.4,1.6,-.3),n,1.55);
         }
       }
       incoming+=vec3(1.,.995,1.)*apertures*occlusion*.94;
       float lampDist=distance(worldPoint,vec3(9.66,1.21,-11.12));
       incoming+=vec3(1.,.62,.28)*.17/(.06+lampDist*lampDist);
       incoming+=vec3(1.,.96,.95)*occlusion*wet*.22;
       incoming*=exposure;
       if (worldPoint.x>13.09 && worldPoint.z<-.3 && worldPoint.z> -3.5)incoming+=vec3(.19,.185,.18)*occlusion;
       if (worldPoint.x<10.6 && worldPoint.z<.3 && worldPoint.z> -6.92)incoming*=vec3(.91,.88,.87);

       ${
         finish === "floor"
           ? `
         diffuseColor.rgb=mix(diffuseColor.rgb,diffuseColor.rgb*vec3(1.32,1.66,2.13)+vec3(.057,.054,.049),wet);
       `
           : ""
       }
       ${
         finish === "linen"
           ? `
         float fuzz=pow(1.-abs(dot(normal,normalize(vViewPosition))),3.);
         incoming+=vec3(.39,.36,.32)*fuzz*occlusion;
       `
           : ""
       }
       ${
         traced
           ? `
         // Preserve contact shadows and bound radiance at window edges.
         float energy=dot(transport,vec3(.2126,.7152,.0722));
         vec3 illum=transport/(.85+.43*energy);
         // Preserve the cooler shade of the porch and the brighter wet rooms.
         vec3 bounceColor=illum*vec3(.82,.875,.97)*mix(1.,1.29,wet);
         float influence=smoothstep(.01,.19,energy)*.52*(1.-outdoor)*(1.-porch);
         incoming=mix(incoming,bounceColor+incoming*.13,influence);
       `
           : ""
       }
       reflectedLight.indirectDiffuse=diffuseColor.rgb*incoming*(1.-metalnessFactor);
       reflectedLight.indirectSpecular*=occlusion;
       ${
         finish === "floor"
           ? `
       vec3 reflection=reflect(-normalize(cameraPosition-worldPoint),n);
       if(reflection.x<-.05 && worldPoint.x<10.52 && worldPoint.y<.16){
          vec3 hit=worldPoint+reflection*((6.-worldPoint.x)/reflection.x);
          float edge=min(min(abs(hit.z-2.52)-.84,abs(hit.z-6.42)-1.17),
                         min(abs(hit.z+9.475)-1.13,abs(hit.z+3.505)-.58));
          float sheen=(1.-smoothstep(-.2,.76,edge))*(1.-smoothstep(2.1,3.65,hit.y));
          reflectedLight.indirectSpecular+=vec3(1.,.929,.84)*sheen*pow(1.-roughnessFactor,3.)*.76*occlusion;
       }
       `
           : ""
       }
       ${finish === "water" ? `reflectedLight.indirectSpecular*=.25;` : ""}

       reflectedLight.directDiffuse*=(.42+.58*occlusion)*exposure;
       reflectedLight.directSpecular*=exposure;
    `,
          );
      };
      materials[finish] = material;
    }),
  );
  return materials;
}

async function geometry(file = "villa.bin.gz") {
  const response = await fetch(file);
  if (!response.ok) throw Error("Missing walk geometry");
  const buffer = await response.arrayBuffer();
  if (new Uint8Array(buffer, 0, 1)[0] !== 31) return buffer;
  return new Response(
    new Blob([buffer]).stream().pipeThrough(new DecompressionStream("gzip")),
  ).arrayBuffer();
}
export async function detailed({
  renderer,
  scene,
  site,
  textures,
  mirrors,
  sun,
  sky,
  terrace,
  bounce,
  variant,
}) {
  const lighting = { value: new T.Vector3() };
  const preset = variant === "lit" ? site.realism.preset : variant;
  const settings = {
    indirect: [0.43, 0.68, 2.12, 6.7, 17],
    coastal: [0.435, 0.68, 2.08, 5.8, 12],
    clear: [0.42, 0.81, 1.92, 6.85, 17],
    diffuse: [0.52, 0.74, 1.85, 3.9, 9],
  }[preset] || [0.435, 0.68, 2.08, 5.8, 12];
  const [data, binary, environment] = await Promise.all([
    fetch("villa.json").then((r) => r.json()),
    geometry(),
    new T.TextureLoader().loadAsync("table_mountain_1.webp"),
  ]);
  const irradiance = preset === "indirect" ? await geometry("light.gz") : null;
  let lightOffset = 0;
  const materials = await surfaces(
    new Set([
      ...data.draws.map((r) => r.finish),
      ...Object.values(data.finishes || {}).map((p) => p.base),
    ]),
    textures,
    variant,
    lighting,
    irradiance !== null,
  );
  const applyFinishes =
    data.finishes && variant === "lit"
      ? (await import("./item-materials.js")).itemMaterials(data, materials)
      : (_, finish) => materials[finish];
  const layers = {};
  let offset = 0;
  for (const { group, finish, count, size, ranges } of data.draws) {
    const g = new T.BufferGeometry();
    function stream(name, type, dim, normalise = false) {
      const a = new type(binary, offset, count * dim);
      g.setAttribute(name, new T.BufferAttribute(a, dim, normalise));
      offset += a.byteLength;
    }
    stream("position", Float32Array, 3);
    stream("uv", Float32Array, 2);
    stream("normal", Int8Array, 3, true);
    stream("color", Uint8Array, 3, true);
    stream("lightProbe", Uint8Array, 3, true);
    if (irradiance) {
      g.setAttribute(
        "indirect",
        new T.BufferAttribute(
          new Uint8Array(irradiance, lightOffset, 3 * count),
          3,
          true,
        ),
      );
      lightOffset += 3 * count;
    }
    offset = (offset + 3) & ~3;
    g.setIndex(new T.BufferAttribute(new Uint32Array(binary, offset, size), 1));
    offset += 4 * size;
    const m = new T.Mesh(g, applyFinishes(g, finish, ranges));
    m.name = group + "/" + finish;
    m.castShadow = !["water", "glass", "sheer", "frost"].includes(finish);
    m.receiveShadow = true;
    if (!layers[group]) {
      layers[group] = new T.Group();
      scene.add(layers[group]);
    }
    layers[group].add(m);
  }
  if (irradiance && lightOffset !== irradiance.byteLength)
    throw Error("Mismatched light data");
  if (offset !== binary.byteLength) throw Error("Inconsistent walk geometry");
  environment.mapping = T.EquirectangularReflectionMapping;
  environment.colorSpace = T.NoColorSpace;
  scene.backgroundIntensity = 3.7;
  scene.environment = environment;
  scene.environmentIntensity = 0.73;
  renderer.toneMapping = T.NeutralToneMapping;
  for (const [kind, x, y, z, w, h, d, yaw] of Object.values(site.objects)) {
    if (kind !== "mirror") continue;
    const surface = new Reflector(new T.PlaneGeometry(w - 0.029, h - 0.029), {
      color: 0x979997,
      textureWidth: 360,
      textureHeight: 512,
      multisample: 0,
      clipBias: 0.0001,
    });
    surface.position.set(x, y + h / 2, z);
    surface.rotation.y = (yaw * Math.PI) / 180;
    surface.translateZ(d / 2 + 0.002);
    surface.visible = false;
    mirrors.push(surface);
    layers.shell.add(surface);
  }
  const [, x, , z, width] = site.objects.entrance;
  const pivot = new T.Vector3(x, 0, z - width / 2);
  return (roof, walk, openDoor = walk) => {
    layers.service.visible = roof && !walk;
    layers.entrance.visible = roof;
    layers.entrance.rotation.y = openDoor ? Math.PI / 2 : 0;
    layers.entrance.position
      .copy(pivot)
      .sub(pivot.clone().applyQuaternion(layers.entrance.quaternion));
    layers.shell.visible = roof;
    layers.cut.visible = !roof;
    scene.background = walk ? environment : null;
    sun.position.set(-17, 10, settings[4]);
    sun.intensity = walk ? settings[3] : 1.65;
    sun.shadow.normalBias = 0.012;
    sky.intensity = 1.45;
    bounce.intensity = 0;
    terrace.intensity = 0;
    lighting.value.set(walk ? settings[0] : 0.83, settings[1], settings[2]);
  };
}

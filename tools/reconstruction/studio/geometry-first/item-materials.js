// Local UVs are in metres. Average the subpixel yarns so the pattern cannot
// flicker as the camera moves. At close range the sling has actual openings.
const weave = `
  vec2 thread = fract(cell)-.5;
  float shade = cos(6.283185*thread.x)*cos(6.283185*thread.y);
  float yarn = max(abs(thread.x),abs(thread.y));
  diffuseColor.rgb*=1.+detail*(.18*shade+.38*(yarn-.33));
`;
const flecks = `
  float nap = hashF(floor(cell))+hashF(floor(cell*1.83)) - 1.;
  diffuseColor.rgb*=1.+.47*nap*detail;
`;
const patterns = {
  "Open weave sling":
    weave +
    `
  if(detail>.45 && yarn<.205*detail)discard;

  diffuseColor.rgb*=.86+.09*detail;
 `,
  "Coated tubular metal": "",
  "Woven upholstery":
    weave +
    flecks +
    `
   vec2 clump=cell*.16;
   float resolved=1.-smoothstep(.5,1.4,max(fwidth(clump.x),fwidth(clump.y)));
  diffuseColor.rgb*=1.+.135*resolved*(hashF(floor(clump))-.5);
 `,
  "Woven linen": weave,
  "Short pile textile": flecks,
  "Looped towelling": flecks + weave,
  "Basket weave":
    weave +
    `
  vec2 strand=fract(cell)-.5;
  float crossing=mod(floor(cell.x)+floor(cell.y),2.);
  float edge=mix(strand.x,strand.y,crossing);
  diffuseColor.rgb*=1.+detail*(.14-1.7*edge*edge);
 `,
  "Brushed steel": `
  float groove=hashF(vec2(floor(cell.y),floor(cell.x*.008)));
  diffuseColor.rgb*=1.+(.065+.15*detail)*(groove-.5);
 `,
  "Grained wood": `
  float wave=sin(cell.x*.28)+.35*sin(cell.x*.83+cell.y*.73);
  float fibre=cell.y+.22*wave+.14*sin(.37*cell.y);
  float line=sin(fibre*6.283185+1.3*sin(fibre*2.1));
  float streak=hashF(vec2(floor(fibre*4.),floor(cell.x*.13)));
  diffuseColor.rgb*=1.+detail*(.12*line+.13*(streak-.5))+.06*sin(fibre*1.21);
 `,
  "Wood plank flooring": `
  float board=floor(cell.x);
  float glint=hashF(vec2(board,floor(cell.y*.13+hashF(vec2(1.,board)))));
  diffuseColor.rgb*=.9+.17*glint;
 `,
  "Honed stone": `
  float grit=hashF(floor(cell*85.));
  diffuseColor.rgb*=.93+.14*grit;
 `,
  "Pool mosaic": `
  vec2 border=abs(fract(cell)-.5);
  float joint=smoothstep(.45-fwidth(cell.x)*.15,.49+fwidth(cell.x)*.15,max(border.x,border.y));
  // The tile returns on the water side of the pool. Keep exterior coping pale.
  vec2 p=worldPoint.xz;
  if(p.x> -2.19&&p.x<1.68&&p.y> -6.825&&p.y<1.91){
    vec3 tile=vec3(.035,.39,.45)*(.64+.55*hashF(floor(cell)));
    diffuseColor.rgb*=mix(tile,vec3(.64,.76,.8),joint*detail);
  }
 `,
};
function finishMaterial(source, profile) {
  const material = source.clone();
  const { material: name, roughness, metalness, pitch, vertical } = profile;

  material.roughness = roughness;
  material.metalness = metalness;
  const pattern = patterns[name] || "";
  const fabric = [
    "Woven upholstery",
    "Short pile textile",
    "Looped towelling",
    "Woven linen",
  ].includes(name);
  // The lighting callback is shared with the original tour. Keep the
  // transport, mirrors and shadow controls while changing the optical response.
  material.customProgramCacheKey = () =>
    source.customProgramCacheKey() + JSON.stringify(profile);
  material.onBeforeCompile = (shader, renderer) => {
    source.onBeforeCompile(shader, renderer);
    if (pattern) {
      shader.vertexShader =
        "varying vec2 surveyUV;\n" +
        shader.vertexShader.replace(
          "#include <uv_vertex>",
          "#include <uv_vertex>\nsurveyUV=uv;",
        );
      shader.fragmentShader =
        `
       varying vec2 surveyUV;
       float hashF(vec2 p){
         vec3 t=fract(vec3(p.xyx)*.1031);
         t+=dot(t,t.yzx+33.33);
         return fract((t.x+t.y)*t.z);
       }
       ` +
        shader.fragmentShader.replace(
          "#include <alphatest_fragment>",
          `
          vec2 cell=surveyUV.${vertical ? "yx" : "xy"}/${pitch.toFixed(6)};
          float detail=1.-smoothstep(.33,1.6,max(fwidth(cell.x),fwidth(cell.y)));
          ${pattern}
          #include <alphatest_fragment>
        `,
        );
    }
    if (
      name === "Brushed steel" ||
      name === "Polished metal" ||
      name === "Glazed ceramic" ||
      name === "Gloss enamel"
    ) {
      // Approximate highlights from nearby openings, including the softly
      // stretched band reflected on the refrigerator doors.
      shader.fragmentShader = shader.fragmentShader.replace(
        "#include <opaque_fragment>",
        `
        vec3 viewer=normalize(cameraPosition-worldPoint);
        vec3 reflected=reflect(-viewer,inverseTransformDirection(normal,viewMatrix));
        float spread=max(.06,roughnessFactor);
        float stripe=exp(-pow(abs(reflected.y-.14)/spread,2.));
        float light=pow(max(0.,dot(reflected,normalize(vec3(-.86,.31,.41)))),4./spread);
        float windowGlow=mix(light,stripe,${name === "Brushed steel" ? "0.74" : "0.08"});
        outgoingLight+=vec3(.97,.987,1.)*windowGlow*(.049+.043*metalnessFactor)*probe.r;
        #include <opaque_fragment>
      `,
      );
    }
    if (fabric) {
      shader.fragmentShader = shader.fragmentShader.replace(
        "#include <opaque_fragment>",
        `
        float rim=pow(1.-abs(dot(normal,normalize(vViewPosition))),3.);
        outgoingLight+=.18*rim*sqrt(max(diffuseColor.rgb,vec3(.0)))*probe.r;
        #include <opaque_fragment>
      `,
      );
    }
  };
  return material;
}

// Split only changed index ranges. Preserve every triangle and its normal,
// colour, UV, ambient occlusion and baked light samples.
export function itemMaterials(data, materials) {
  const cache = new Map();
  return (g, finish, ranges) => {
    if (!ranges?.length) return materials[finish];
    const palette = [materials[finish]];
    let end = 0;
    for (const [start, count, key] of ranges) {
      if (
        start < end ||
        count <= 0 ||
        start % 3 ||
        count % 3 ||
        start + count > g.index.count
      )
        throw Error("Invalid material range " + key);
      if (start > end) g.addGroup(end, start - end, 0);
      const profile = data.finishes[key];
      const signature = JSON.stringify(profile);
      if (!cache.has(signature))
        cache.set(signature, finishMaterial(materials[profile.base], profile));
      const material = cache.get(signature);
      if (!palette.includes(material)) palette.push(material);
      g.addGroup(start, count, palette.indexOf(material));
      end = start + count;
    }
    if (end < g.index.count) g.addGroup(end, g.index.count - end, 0);
    return palette;
  };
}

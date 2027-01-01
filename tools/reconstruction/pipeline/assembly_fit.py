"""Match local observations to solids in the shared Villa Jambo frame."""

from collections import defaultdict

from roof_joints import full_depth_joint, hip_plane, underside_plane


def bound_view(view, lock):
    """Resolve a mask in the merged model without editing its source observation."""
    mapping = lock.get("bindings", {}).get(str(view["photo"]))
    if not mapping:
        return view

    def expand(keys):
        return list(dict.fromkeys(t for k in keys for t in mapping.get(k, [k])))

    marks = []
    for m in view["marks"]:
        item = m | {"keys": expand(m["keys"])}
        if "include" in m:
            item["include"] = expand(m["include"])
        marks.append(item)
    return view | {"marks": marks}


def validate_inventory(views, lock):
    """Every solid needs an observation and every observation needs a solid."""
    inventory = set()
    for i, v in views.items():
        local = lock["bindings"].get(str(i), {})
        if local.keys() - v["objects"].keys():
            raise ValueError(f"Unreviewed binding in photo {i}")
        for key in v["objects"]:
            members = local.get(key, [key])
            if not members or len(set(members)) != len(members):
                raise ValueError(f"Invalid assembly for {i}/{key}")
            inventory.update(members)
    if inventory != set(lock["objects"]):
        raise ValueError("Merge changed the reviewed inventory")


def shared_shell(views, lock):
    """Assemble the two roof slopes with their surveyed hips, returns and seats."""
    objects = lock["objects"]
    bindings = defaultdict(dict)
    lock["bindings"] = bindings
    living, kitchen = (views[i]["objects"] for i in (10, 8))
    # Use one complete supporting frame. Independently averaging the timbers
    # destroys their cuts, which are equations in world coordinates.
    for m in views[10]["marks"]:
        if m.get("id") and m["phase"] == "shell":
            objects[m["id"]] = living[m["id"]].copy()

    def replace(key, *targets):
        for i, v in views.items():
            if key in v["objects"]:
                bindings[str(i)][key] = list(targets)
        del objects[key]

    # Shared roof members have local IDs in each survey. Two of the Kitchen
    # names also occur in Living on a separate, lower pitch over the hall.
    canonical = {ident: k for k, ident in views[10]["shared_members"].items()}
    for source, ident in views[8]["shared_members"].items():
        target = canonical[ident]
        if source == target:
            continue
        if source in living:
            bindings["8"][source] = [target]
        else:
            replace(source, target)

    # Preserve the concealed pair flanking the kitchen return as well as
    # the distinct members carried by the hall tie in Living.
    for j in (1, 2, 4, 5, 6):
        key = f"roof.east-{j}"
        lower = f"entry.hallRafter{j}"
        bindings["10"][key] = [lower]
        objects[lower] = objects[key]
        if j in (1, 2):
            objects[key] = kitchen[key].copy()
    # The upper east rafters share a section and run between the same
    # supports. Keep the observed stations along the length of the roof.
    section = kitchen["roof.east-2"]
    for k in list(objects):
        if k.startswith("p07.eastSupport") or k in (
            "roof.east-3",
            "roof.east-4",
            "roof.east-5",
            "roof.east-6",
            "p04.east7",
            "p04.east8",
        ):
            objects[k] = [*section[:3], objects[k][3], *section[4:]]
    for n in range(1, 6):
        replace(f"p04.valley{n}", f"p07.eastSupport{n + 2}")

    # The Dining view looks across the upper rafters from beside the
    # island. Its pitched member bears on the ridge, not the hall tie.
    bindings["4"]["p04.rafter"] = ["p10.ovenFront"]
    # The outer shingled slopes seen from the pool extend past the walls.
    # Preserve both of them independently of the interior ceiling surveys.
    for source, target in [
        ("main.roof1", "pool.westDeck"),
        ("bedroom.westRoof", "pool.bedroomDeck"),
    ]:
        bindings["1"][source] = [target]
    exterior_roof(views[1], objects)
    bindings["1"]["pool.mainRidgeSeat"] = [
        "pool.mainRidgeSeat",
        "pool.capRail",
        "pool.capBoard",
    ]
    objects["bedroom.westRoof"] = views[12]["objects"]["bedroom.westRoof"].copy()

    # The Hall survey's inferred solid walls span openings that the
    # neighbouring photographs resolve into jambs, piers and lintels.
    replace(
        "shell.terraceWest",
        "terrace.pierM",
        "terrace.pier",
        "dining.wall",
        "dining.corner",
    )
    replace("shell.officeWest", "terrace.pierM", "terrace.header")
    replace("p04.terraceEnd", "terrace.header")
    replace(
        "shell.officeback",
        "p04.officeback",
        "p04.officebase",
        "p04.officeleft",
        "p04.officehead",
    )
    replace("p07.valleyWall", "shell.entryCorner", "p10.east")
    rear = objects["p04.officeback"]
    east = objects["p10.east"]
    lo, hi = rear[3], east[3] - east[4] / 2
    corner = objects["shell.entryCorner"].copy()
    corner[3:5] = [(lo + hi) / 2, hi - lo]
    objects["shell.entryCorner"] = corner
    replace("p07.officecorner", "p04.officereturn", "entry.partition")
    objects["entry.partition"] = views[4]["objects"]["entry.partition"].copy()
    replace("p07.upperBase", "p04.officeCrown", "entry.upper")
    replace("p07.benchShoulder", "p10.benchEnd", "entry.benchwall")
    replace("p07.benchCap", "p10.benchTop", "entry.gable")

    # Same station on the office wall, within 3 mm in the two surveys.
    replace("office.rafter5", "office.rafter4")
    office_hip(views, objects)
    west = objects["main.roof1"]
    lo, hi = rear[3] - rear[6] / 2, west[3] + west[6] / 2
    floor = objects["main.floor"]
    floor[3], floor[6] = (lo + hi) / 2, hi - lo
    lock["bindings"] = dict(bindings)
    validate_inventory(views, lock)


def office_hip(views, objects):
    from hip_fit import HIP, RIDGE, WEST, refit
    from shell_reconcile import hip_profile

    west = objects[WEST]
    hip = views[7]["objects"][HIP][:9]
    plane = hip_plane(west, hip)
    west.extend(plane.tolist())
    objects[HIP] = hip + (-plane).tolist()
    if not full_depth_joint(west, objects[HIP]):
        raise ValueError("Open office hip")
    rows = {k: objects[k] for k in (WEST, RIDGE, HIP)}
    for i in (4, 7):
        fitted = refit(views[i], rows, hip_profile())["objects"]
        for k, r in fitted.items():
            if (
                k.startswith(("p07.hip", "p07.westrafter", "p04.west"))
                and k != "p04.westFront"
            ):
                objects[k] = r
    # The west lintel now seats against both faces at the diagonal.
    objects["terrace.header"].extend(underside_plane(objects[HIP]).tolist())
    template = objects["office.rafter4"]
    objects["p04.westFront"] = [
        *template[:3],
        objects["p04.westFront"][3],
        *template[4:],
    ]


def exterior_roof(pool, objects):
    """Fit the two shingled sheets over the unmodified interior structure.

    The 40 mm covering and hidden extent are estimates. The surveyed
    skew at the pool eave and both ridges stay fixed. Recompute the
    valley and rake seats together, including at the bedroom end.
    """
    from shell_connectivity import trim_roofs

    sheets = {
        k: r[:9]
        for k, r in pool["objects"].items()
        if r[0] == "roof" or k == "pool.farRake"
    }
    sheets["pool.upperSlope"] = [
        "roof",
        8.232019833178,
        4.157095170148,
        -2.446913619805,
        5.033072155243,
        0.04,
        21.416555880487,
        3.5,
        23.025492008528,
    ]
    sheets["pool.nearHip"] = [
        "roof",
        9.863962267667,
        4.798,
        2.677739248498,
        3.0,
        0.04,
        12.0,
        9.84019174591,
        15.198269477657,
    ]
    # Split the seat at the return into a narrow rail and a bearing board.
    # Both inferred pieces bear against the measured upper ridge and the hip.
    sheets["pool.capRail"] = [
        "beam",
        10.770075345007,
        4.911414703,
        2.16049499593,
        3.271925215494,
        0.25,
        0.018,
        -86.5,
        0,
    ]
    sheets["pool.capBoard"] = [
        "beam",
        10.745601373718,
        4.911414703,
        2.481087064967,
        2.634925215494,
        0.25,
        0.07,
        -86.5,
        0,
    ]
    seats = pool["roof_seats"] + [
        [k, "pool.nearHip", "top"] for k in ("pool.capRail", "pool.capBoard")
    ]
    fitted = trim_roofs(sheets, pool["roof_hips"], seats=seats)
    fitted["pool.westDeck"] = fitted.pop("main.roof1")
    fitted["pool.bedroomDeck"] = fitted.pop("bedroom.westRoof")
    objects.update(fitted)


def dining_fit(lock):
    """Align the dining view with the shared roof and the two open sight lines."""
    # The principal point is an estimate from the doorway and rafter
    # silhouettes. The original independent calibration remains under review.
    lock["cameras"]["4"] = [
        6.369542226,
        1.543074624,
        7.107467582,
        0.698268106,
        -0.097967599,
        1.315368448,
        0.037990493,
        181.060349,
        38.60477,
    ]
    o = lock["objects"]
    # Match both halves of the instrument as a unit against its shelf.
    for k, x in (("office.guitar", 8.28), ("office.guitarneck", 8.285)):
        o[k][1] = x
    # Two upper members follow the same section and terminate on the same
    # ridge and header. A skewed estimate intersected the neighbouring beam.
    template = o["roof.east-1"]
    for k, z in (("p10.ovenFront", 4.2), ("p04.east7", 3.9)):
        o[k] = [*template[:3], z, *template[4:]]

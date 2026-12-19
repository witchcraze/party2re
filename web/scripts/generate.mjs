// Generates src/api/schema.gen.ts from the published OpenAPI document.
// openapi-typescript ignores if/then, so the Gateway's per-action request and
// result conditions are first lifted into GatewayActionParams/GatewayActionResults
// maps keyed by ActionID. An unrecognized condition fails generation.
// References into a component's interior (such as a header's schema) are
// inlined because the generated component types cannot be indexed that way.
import fs from "node:fs";
import openapiTS, { astToString } from "openapi-typescript";

const source = new URL("../../docs/api/openapi.json", import.meta.url);
const target = new URL("../src/api/schema.gen.ts", import.meta.url);

function liftActionConditions(doc) {
  const schemas = doc.components.schemas;
  const lift = (schemaName, field, mapName) => {
    const schema = schemas[schemaName];
    const map = { type: "object", additionalProperties: false, properties: {}, required: [] };
    for (const cond of schema.allOf ?? []) {
      const action = cond.if?.properties?.action?.const;
      const value = cond.then?.properties?.[field];
      const extraIf = Object.keys(cond.if?.properties ?? {}).length !== 1;
      const extraThen = Object.keys(cond.then?.properties ?? {}).length !== 1;
      if (typeof action !== "string" || !value || extraIf || extraThen || cond.else) {
        throw new Error(`${schemaName}: unsupported allOf condition ${JSON.stringify(cond).slice(0, 200)}`);
      }
      if (action in map.properties) throw new Error(`${schemaName}: duplicate condition for ${action}`);
      map.properties[action] = value;
      if (cond.then.required?.includes(field) || schema.required?.includes(field)) map.required.push(action);
    }
    delete schema.allOf;
    schemas[mapName] = map;
  };
  lift("CharacterActionRequest", "params", "GatewayActionParams");
  lift("CharacterActionSuccess", "result", "GatewayActionResults");
  return doc;
}

// SceneSnapshot selects data by kind and location_id. Each condition is lifted into
// one variant per kind and named location; a kind's remaining locations share a
// variant whose location_id stays a plain string. A variant combines every
// condition that applies to it, as JSON Schema does.
function liftSceneConditions(doc) {
  const { allOf, ...base } = doc.components.schemas.SceneSnapshot;
  const scene = { ...base, allOf };
  const values = (schema) => (schema === undefined ? undefined : "const" in schema ? [schema.const] : schema.enum);
  const conditions = (scene.allOf ?? []).map((cond) => {
    const keys = Object.keys(cond.if?.properties ?? {});
    const kinds = values(cond.if?.properties?.kind);
    const locations = values(cond.if?.properties?.location_id) ?? values(cond.then?.properties?.location_id);
    const thenKeys = Object.keys(cond.then ?? {}).filter((key) => !["properties", "required", "not"].includes(key));
    const unreadLocation = keys.includes("location_id") && !values(cond.if.properties.location_id);
    if (!kinds || unreadLocation || keys.some((key) => key !== "kind" && key !== "location_id") || thenKeys.length || cond.else) {
      throw new Error(`SceneSnapshot: unsupported allOf condition ${JSON.stringify(cond).slice(0, 200)}`);
    }
    return { kinds, locations, properties: cond.then.properties ?? {}, required: cond.then.required ?? [] };
  });
  const variants = scene.properties.kind.enum.flatMap((kind) => {
    const own = conditions.filter((c) => c.kinds.includes(kind));
    const named = [...new Set(own.flatMap((c) => (c.properties.location_id ? [] : (c.locations ?? []))))];
    return [...named.map((location) => [kind, location]), [kind, undefined]].map(([kind, location]) => {
      const applying = own.filter((c) => !c.locations || c.locations.includes(location) || c.properties.location_id);
      const properties = { ...scene.properties, kind: { const: kind } };
      if (location !== undefined) properties.location_id = { const: location };
      for (const name of new Set(applying.flatMap((c) => Object.keys(c.properties)))) {
        if (name === "location_id") {
          properties.location_id = applying.find((c) => c.properties.location_id).properties.location_id;
          continue;
        }
        let parts = applying.map((c) => c.properties[name]).filter(Boolean);
        // A oneOf that lists another applying part's $ref adds nothing to it.
        parts = parts.filter((part) => !part.oneOf?.some((member) => parts.some((other) => other.$ref === member.$ref)));
        properties[name] = { allOf: [scene.properties[name], ...parts].filter((part) => part && Object.keys(part).length) };
      }
      return { ...base, properties, required: [...new Set([...base.required, ...applying.flatMap((c) => c.required)])] };
    });
  });
  doc.components.schemas.SceneSnapshot = { oneOf: variants };
  return doc;
}

function inlineInteriorRefs(doc) {
  const resolve = (ref) =>
    ref.slice(2).split("/").reduce((node, key) => node[key.replaceAll("~1", "/").replaceAll("~0", "~")], doc);
  const walk = (node) => {
    if (Array.isArray(node)) return node.map(walk);
    if (node === null || typeof node !== "object") return node;
    // #/components/<kind>/<name> is a whole component; anything deeper is interior.
    if (typeof node.$ref === "string" && node.$ref.split("/").length > 4) return walk(resolve(node.$ref));
    return Object.fromEntries(Object.entries(node).map(([key, value]) => [key, walk(value)]));
  };
  return walk(doc);
}

const doc = liftSceneConditions(liftActionConditions(inlineInteriorRefs(JSON.parse(fs.readFileSync(source, "utf8")))));
fs.writeFileSync(target, "// Generated by scripts/generate.mjs. Do not edit.\n" + astToString(await openapiTS(doc)));

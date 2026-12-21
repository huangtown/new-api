const SEEDANCE_MODEL = "seedance-2.5-m1";
const SEEDANCE_RESOLUTIONS = ["480p", "720p", "1080p"];
// Set this to false to stop charging reference-video duration while keeping
// reference-video requests enabled.
const SEEDANCE_BILL_REFERENCE_DURATION = true;
const SEEDANCE_MAX_REFERENCE_VIDEO_SECONDS = 30;
const SEEDANCE_USAGE_SCHEMA = {
  seconds: {
    type: "number",
    unit: "second",
    description: { en: "Video generation unit price", zh: "视频生成单价" },
  },
  input_video_seconds: {
    type: "number",
    unit: "second",
    description: { en: "Input video unit price", zh: "输入视频单价" },
  },
  resolution: {
    enum: SEEDANCE_RESOLUTIONS,
    enumLabels: {
      "480p": { en: "480p", zh: "480p" },
      "720p": { en: "720p", zh: "720p" },
      "1080p": { en: "1080p", zh: "1080p" },
    },
    description: { en: "Output video resolution", zh: "输出视频分辨率" },
  },
  video_input: {
    enum: ["none", "video"],
    enumLabels: {
      none: { en: "No reference video", zh: "无视频参考" },
      video: { en: "With reference video", zh: "带视频参考" },
    },
    description: { en: "Reference video input", zh: "视频参考输入" },
  },
};
const SEEDANCE_USAGE_EXAMPLES = [
  { label: "480p · 无视频参考 · 5s", facts: { seconds: 5, input_video_seconds: 0, resolution: "480p", video_input: "none" } },
  { label: "480p · 带视频参考 · 5s + 10s", facts: { seconds: 5, input_video_seconds: 10, resolution: "480p", video_input: "video" } },
  { label: "720p · 无视频参考 · 5s", facts: { seconds: 5, input_video_seconds: 0, resolution: "720p", video_input: "none" } },
  { label: "720p · 带视频参考 · 5s + 10s", facts: { seconds: 5, input_video_seconds: 10, resolution: "720p", video_input: "video" } },
  { label: "1080p · 无视频参考 · 5s", facts: { seconds: 5, input_video_seconds: 0, resolution: "1080p", video_input: "none" } },
  { label: "1080p · 带视频参考 · 5s + 10s", facts: { seconds: 5, input_video_seconds: 10, resolution: "1080p", video_input: "video" } },
];

export const meta = {
  apiVersion: 1,
  key: "jimeng",
  name: "Jimeng",
  icon: "Jimeng.Color",
  description: {
    en: "Volcengine Jimeng video generation from text, images, keyframes or references",
    zh: "火山引擎即梦视频生成，支持文生视频、图生视频、首尾帧及参考素材",
  },
  version: "1.4.6",
  author: { name: "QuantumNous" },
  channelTypes: [51],
  models: ["jimeng_vgfm_t2v_l20", SEEDANCE_MODEL],
  fetchMode: "per_task",
  upstreams: ["vendor", "new_api"],
  usageSchema: {
    // Requested video duration in seconds. S2.0 Pro is fixed at 5; 3.0 req_keys allow 5 or 10.
    seconds: {
      type: "number",
      unit: "second",
      description: { en: "Video generation unit price", zh: "视频生成单价" },
    },
    // Product tier derived from the final outbound req_key.
    product: {
      enum: ["s2_pro", "v30_720p", "v30_1080p", "v30_pro"],
      enumLabels: {
        s2_pro: { en: "S2.0 Pro", zh: "S2.0 Pro" },
        v30_720p: { en: "3.0 720p", zh: "3.0 720p" },
        v30_1080p: { en: "3.0 1080p", zh: "3.0 1080p" },
        v30_pro: { en: "3.0 Pro", zh: "3.0 Pro" },
      },
      description: { en: "Product tier", zh: "产品档位" },
    },
  },
  usageExamples: [
    { label: "S2.0 Pro 5s", facts: { seconds: 5, product: "s2_pro" } },
    { label: "3.0 720P 5s", facts: { seconds: 5, product: "v30_720p" } },
    { label: "3.0 720P 10s", facts: { seconds: 10, product: "v30_720p" } },
    { label: "3.0 1080P 5s", facts: { seconds: 5, product: "v30_1080p" } },
    { label: "3.0 1080P 10s", facts: { seconds: 10, product: "v30_1080p" } },
    { label: "3.0 Pro 5s", facts: { seconds: 5, product: "v30_pro" } },
    { label: "3.0 Pro 10s", facts: { seconds: 10, product: "v30_pro" } },
  ],
  usageProfiles: [{ models: [SEEDANCE_MODEL], schema: SEEDANCE_USAGE_SCHEMA, examples: SEEDANCE_USAGE_EXAMPLES }],
  protocols: [{ name: "openai_responses", supports: ["stream", "sync", "background"] }, "openai_video"],
  // Jimeng's Bearer API, which takes the bodies of the signed
  // CVSync2AsyncSubmitTask and CVSync2AsyncGetResult actions; the gateway also
  // serves each route under /jimeng.
  routes: [
    { method: "POST", path: "/jimeng/", type: "dynamic", decode: "decodeLegacyAction", render: "renderLegacyTask" },
    { method: "POST", path: "/api/common/v3/submit_task_v2", type: "submit", decode: "submitTask", render: "taskSubmitted" },
    { method: "POST", path: "/api/common/v3/get_result_v2", type: "dynamic", decode: "getResult", render: "taskResult" },
  ],
};

function trimmed(value) {
  return String(value || "").trim();
}

function responsesInput(req) {
  const texts = [];
  const input = req.input;
  if (typeof input === "string") texts.push(input);
  else if (Array.isArray(input)) {
    for (const item of input) {
      if (typeof item === "string") {
        texts.push(item);
        continue;
      }
      if (!item || typeof item !== "object" || Array.isArray(item)) continue;
      const content = item.content === undefined ? [item] : Array.isArray(item.content) ? item.content : [item.content];
      for (const part of content) {
        if (typeof part === "string") {
          texts.push(part);
          continue;
        }
        if (!part || typeof part !== "object" || Array.isArray(part)) continue;
        if (["input_text", "text"].includes(part.type) && typeof part.text === "string") texts.push(part.text);
        if (["input_image", "image_url"].includes(part.type)) throw new Error("Jimeng Responses supports text input only");
      }
    }
  }
  return texts
    .filter(function (text) {
      return trimmed(text);
    })
    .join("\n");
}

function responsesVideoText(ctx) {
  const artifact = ctx && ctx.artifacts && ctx.artifacts.video;
  const url = trimmed(artifact && artifact.url);
  if (!url) throw new Error("video artifact is unavailable");
  const escaped = url.replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  return '<video controls src="' + escaped + '"></video>';
}

function isRelay(apiKey) {
  return String(apiKey || "").startsWith("sk-");
}

// The host signal is authoritative on New API channels; the sk- key prefix
// stays as the heuristic for legacy type-51 channels pointed at a gateway.
function viaGateway(ctx) {
  return !!(ctx.upstream && ctx.upstream.kind === "new_api") || isRelay(ctx.apiKey);
}

// Jimeng's common error codes for the statuses the gateway answers with
// (volcengine.com/docs/6444/69728).
const ERROR_CODES = { 400: 50200, 401: 50400, 403: 50400, 404: 50402, 413: 50213, 429: 50429 };

function vendorImageCount(body) {
  return (Array.isArray(body.image_urls) ? body.image_urls.length : 0) + (Array.isArray(body.binary_data_base64) ? body.binary_data_base64.length : 0);
}

function actionForImageCount(imageCount) {
  if (imageCount > 1) return "first_tail_to_video";
  if (imageCount === 1) return "image_to_video";
  return "text_to_video";
}

function nativeBody(ctx) {
  if (!ctx.body || ctx.body.kind !== "json") throw new Error("JSON body required");
  const requestBody = ctx.body.value;
  return requestBody && typeof requestBody === "object" ? requestBody : {};
}

function decodeLegacyAction(ctx) {
  const body = nativeBody(ctx);
  const action = ((ctx.query || {}).Action || [])[0];
  if (!action) throw new Error("Action query parameter is required");
  if (action === "CVSync2AsyncGetResult") {
    if (typeof body.task_id !== "string" || body.task_id.trim() === "") {
      throw new Error("task_id is required for CVSync2AsyncGetResult");
    }
    return { kind: "query", taskIds: [body.task_id] };
  }
  if (action !== "CVSync2AsyncSubmitTask") throw new Error("unsupported Jimeng Action");

  const model = typeof body.req_key === "string" ? body.req_key : "";
  let images = [];
  if (Array.isArray(body.image_urls)) images = images.concat(body.image_urls);
  if (Array.isArray(body.binary_data_base64)) images = images.concat(body.binary_data_base64);
  if (images.length === 0 && Array.isArray(body.images)) images = body.images;
  if (images.length === 0 && typeof body.image === "string" && body.image.trim()) images = [body.image];
  return {
    kind: "submit",
    model,
    action: actionForImageCount(images.length),
    requestBody: { model, prompt: typeof body.prompt === "string" ? body.prompt : "", images, metadata: body },
  };
}

// Jimeng's own submit body, which the driver sends as is with the channel's
// req_key for Jimeng to check.
function submitTask(ctx) {
  const body = nativeBody(ctx);
  const reqKey = typeof body.req_key === "string" ? body.req_key.trim() : "";
  if (!reqKey) throw new Error("req_key is required");
  return {
    kind: "submit",
    model: reqKey,
    action: actionForImageCount(vendorImageCount(body)),
    requestBody: { model: reqKey, vendorBody: body },
  };
}

// Normalized submissions use the Action API so previously configured gateway
// channels can keep forwarding to gateways without the native Bearer routes.
function endpoint(ctx, action, bearerRoute) {
  const gateway = viaGateway(ctx);
  if (gateway && bearerRoute)
    return ctx.baseUrl + "/jimeng/api/common/v3/" + (action === "CVSync2AsyncGetResult" ? "get_result_v2" : "submit_task_v2");
  return ctx.baseUrl + (gateway ? "/jimeng/" : "/") + "?Action=" + action + "&Version=2022-08-31";
}

function requestHeaders(ctx, method, url, bodyText) {
  const headers = { "Content-Type": "application/json", Accept: "application/json" };
  if (viaGateway(ctx)) {
    headers.Authorization = "Bearer " + ctx.apiKey;
    return headers;
  }
  const parts = ctx.apiKey.split("|");
  if (parts.length !== 2) throw new Error("invalid api key format for jimeng: expected 'ak|sk'");
  const signed = utils.volcSignV4({
    Method: method,
    URL: url,
    Headers: { "Content-Type": "application/json" },
    Body: bodyText,
    AccessKey: parts[0].trim(),
    SecretKey: parts[1].trim(),
    Region: "cn-north-1",
    Service: "cv",
  });
  Object.keys(signed).forEach(function (key) {
    headers[key] = signed[key];
  });
  return headers;
}

const ASPECT_RATIOS = ["16:9", "9:16", "1:1", "4:3", "3:4", "21:9"];
const ASPECT_RATIO_VALUES = [
  ["16:9", 16 / 9],
  ["9:16", 9 / 16],
  ["1:1", 1],
  ["4:3", 4 / 3],
  ["3:4", 3 / 4],
  ["21:9", 21 / 9],
];

function isV3ReqKey(reqKey) {
  return String(reqKey || "").includes("v30");
}

function convertedReqKey(reqKey, imageCount) {
  if (reqKey === "jimeng_vgfm_t2v_l20" && imageCount > 0) return "jimeng_vgfm_i2v_l20";
  if (!reqKey.includes("jimeng_v30")) return reqKey;
  if (reqKey === "jimeng_v30_pro") return "jimeng_ti2v_v30_pro";
  if (imageCount > 1) return reqKey.replace("jimeng_v30", "jimeng_i2v_first_tail_v30").replace(/p$/, "");
  if (imageCount === 1) return reqKey.replace("jimeng_v30", "jimeng_i2v_first_v30").replace(/p$/, "");
  return reqKey.replace("jimeng_v30", "jimeng_t2v_v30");
}

function productForReqKey(reqKey) {
  const key = String(reqKey || "");
  if (key.includes("vgfm") && key.endsWith("_l20")) return "s2_pro";
  if (key === "jimeng_ti2v_v30_pro" || key.includes("v30_pro")) return "v30_pro";
  if (key.includes("1080")) return "v30_1080p";
  if (key.includes("v30")) return "v30_720p";
  throw new Error("unsupported req_key " + key);
}

function isSeedanceReqKey(reqKey) {
  return String(reqKey || "").trim() === SEEDANCE_MODEL;
}

function isLikelyVideoURL(value) {
  const path = String(value || "")
    .toLowerCase()
    .split("?")[0]
    .split("#")[0];
  return [".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi"].some(function (suffix) {
    return path.endsWith(suffix);
  });
}

function seedanceResolution(req) {
  const body = req || {};
  const metadata = body.metadata || {};
  const raw = String(metadata.resolution || body.resolution || metadata.size || body.size || "")
    .trim()
    .toLowerCase();
  if (SEEDANCE_RESOLUTIONS.includes(raw)) return raw;
  const parts = raw.split("x").map(Number);
  if (parts.length === 2 && parts.every(Number.isFinite)) {
    const longest = Math.max(parts[0], parts[1]);
    if (longest >= 1600) return "1080p";
    if (longest >= 1000) return "720p";
    if (longest > 0) return "480p";
  }
  return "720p";
}

function seedanceVideoInput(req) {
  const body = req || {};
  const metadata = body.metadata || {};
  const content = Array.isArray(metadata.content) ? metadata.content : Array.isArray(body.content) ? body.content : [];
  if (
    content.some(function (item) {
      return item && typeof item === "object" && ["video", "video_url", "input_video", "reference_video"].includes(String(item.type || "").toLowerCase());
    })
  ) {
    return "video";
  }
  if (trimmed(metadata.video_url || metadata.input_video || body.video_url || body.input_video)) return "video";
  if (
    Array.isArray(body.images) &&
    body.images.some(function (item) {
      if (typeof item === "string") return isLikelyVideoURL(item);
      return (
        item &&
        typeof item === "object" &&
        String(item.mimeType || item.type || "")
          .toLowerCase()
          .startsWith("video/")
      );
    })
  ) {
    return "video";
  }
  if (isLikelyVideoURL(body.input_reference || metadata.input_reference)) return "video";
  if (Array.isArray(body.video_urls) && body.video_urls.length > 0) return "video";
  if (seedanceRequestURLs(req, "video_urls").length > 0) return "video";
  if (seedanceRequestURLs(req, "referenceVideos").length > 0) return "video";
  return "none";
}

function seedanceSeconds(req) {
  const body = req || {};
  const metadata = body.metadata || {};
  const raw = body.seconds ?? body.duration ?? metadata.seconds ?? metadata.duration;
  const seconds = Number(raw);
  if (!Number.isFinite(seconds) || seconds <= 0) return 5;
  return Math.min(seconds, 3600);
}

function seedanceReferenceSeconds(req) {
  if (!SEEDANCE_BILL_REFERENCE_DURATION || seedanceVideoInput(req) !== "video") return 0;
  const body = req || {};
  const metadata = body.metadata || {};
  const content = Array.isArray(metadata.content) ? metadata.content : Array.isArray(body.content) ? body.content : [];
  const candidates = [
    body.reference_video_duration_seconds,
    body.input_video_duration,
    body.reference_video_duration,
    body.reference_duration,
    metadata.reference_video_duration_seconds,
    metadata.input_video_duration,
    metadata.reference_video_duration,
    metadata.reference_duration,
    body.video_duration,
    metadata.video_duration,
  ];
  for (const item of content) {
    if (!item || typeof item !== "object") continue;
    if (!["video", "video_url", "input_video", "reference_video"].includes(String(item.type || "").toLowerCase())) continue;
    candidates.push(item.duration, item.duration_seconds, item.video_duration, item.input_video_duration);
  }
  let references = [];
  if (Array.isArray(body.referenceVideos)) references = body.referenceVideos;
  else if (Array.isArray(metadata.referenceVideos)) references = metadata.referenceVideos;
  for (const item of references) {
    if (!item || typeof item !== "object") continue;
    candidates.push(item.duration, item.duration_seconds, item.video_duration, item.input_video_duration);
  }
  for (const candidate of candidates) {
    if (candidate === undefined || candidate === null || candidate === "") continue;
    const seconds = Number(candidate);
    if (!Number.isFinite(seconds) || seconds < 0 || seconds > SEEDANCE_MAX_REFERENCE_VIDEO_SECONDS) {
      throw new Error("reference video duration must be between 0 and 30 seconds");
    }
    return seconds;
  }
  // A reference file has no duration in the OpenAI multipart envelope. Reserve
  // the provider's maximum and replace it with measured usage on completion.
  return SEEDANCE_MAX_REFERENCE_VIDEO_SECONDS;
}

function seedanceURLList(value) {
  if (!Array.isArray(value)) return [];
  const urls = [];
  for (const item of value) {
    let url = item;
    if (item && typeof item === "object") url = item.url || item.video_url || item.image_url || item.audio_url;
    if (trimmed(url)) urls.push(trimmed(url));
  }
  return urls;
}

function seedanceRequestURLs(req, field) {
  const body = req || {};
  const metadata = body.metadata || {};
  const direct = seedanceURLList(body[field]);
  return direct.length ? direct : seedanceURLList(metadata[field]);
}

function seedanceContentVideoURLs(req) {
  const body = req || {};
  const metadata = body.metadata || {};
  const content = Array.isArray(metadata.content) ? metadata.content : Array.isArray(body.content) ? body.content : [];
  const urls = [];
  for (const item of content) {
    if (!item || typeof item !== "object") continue;
    if (!["video", "video_url", "input_video", "reference_video"].includes(String(item.type || "").toLowerCase())) continue;
    let source = item.video_url || item.input_video || item.url;
    if (source && typeof source === "object") source = source.url;
    if (trimmed(source)) urls.push(trimmed(source));
  }
  return urls;
}

function submitImageCount(req) {
  const metadata = (req && req.metadata) || {};
  const binaryCount = Array.isArray(metadata.binary_data_base64) ? metadata.binary_data_base64.length : 0;
  const urlCount = Array.isArray(metadata.image_urls) ? metadata.image_urls.length : 0;
  if (binaryCount + urlCount > 0) return binaryCount + urlCount;
  return Array.isArray(req && req.images) ? req.images.length : 0;
}

// The req_key Jimeng receives: a native body's own, through the channel's
// model mapping, or the one the host protocols derive from the model and the
// images.
function submitReqKey(ctx) {
  const req = (ctx && ctx.requestBody) || {};
  if (req.vendorBody) return trimmed((ctx && ctx.upstreamModel) || req.model);
  const metadata = req.metadata || {};
  const base = metadata.req_key || (ctx && (ctx.upstreamModel || ctx.model)) || req.model || "";
  const resolved = convertedReqKey(String(base), submitImageCount(req));
  if (!resolved) throw new Error("req_key is required");
  return resolved;
}

// 3.0 req_keys render 121 frames (5 s) or 241 (10 s); S2.0 Pro is fixed at 5 s.
function outboundSeconds(req, reqKey) {
  if (isSeedanceReqKey(reqKey)) return seedanceSeconds(req);
  if (!isV3ReqKey(reqKey)) return 5;
  const source = (req && (req.vendorBody || req.metadata)) || {};
  if (source.frames !== undefined && source.frames !== null) {
    if (Number(source.frames) === 241) return 10;
    if (Number(source.frames) === 121) return 5;
    throw new Error("frames must be 121 or 241");
  }
  const seconds = Number(req && req.duration);
  return seconds === 10 ? 10 : 5;
}

function aspectRatioFromSize(size) {
  const raw = String(size || "").trim();
  if (ASPECT_RATIOS.indexOf(raw) >= 0) return raw;
  const parts = raw.toLowerCase().split("x");
  if (parts.length !== 2) return "";
  const width = Number(parts[0]);
  const height = Number(parts[1]);
  if (!(width > 0) || !(height > 0)) return "";
  const value = width / height;
  let best = "";
  let bestDiff = Infinity;
  for (let i = 0; i < ASPECT_RATIO_VALUES.length; i++) {
    const diff = Math.abs(value - ASPECT_RATIO_VALUES[i][1]);
    if (diff < bestDiff) {
      bestDiff = diff;
      best = ASPECT_RATIO_VALUES[i][0];
    }
  }
  return best;
}

function outboundAspectRatio(req) {
  const metadata = (req && req.metadata) || {};
  if (ASPECT_RATIOS.indexOf(metadata.aspect_ratio) >= 0) return metadata.aspect_ratio;
  if (ASPECT_RATIOS.indexOf(req && req.aspect_ratio) >= 0) return req.aspect_ratio;
  if (ASPECT_RATIOS.indexOf(metadata.ratio) >= 0) return metadata.ratio;
  if (ASPECT_RATIOS.indexOf(req && req.ratio) >= 0) return req.ratio;
  if (req && req.size) return aspectRatioFromSize(req.size);
  return "";
}

function filePlaceholder(image) {
  if (!image || typeof image !== "object" || Array.isArray(image) || !image.__fileRef) return image;
  const placeholder = { __fileRef: image.__fileRef, encoding: image.encoding };
  if (image.mimeType) placeholder.mimeType = image.mimeType;
  if (image.maxBytes !== undefined && image.maxBytes !== null) placeholder.maxBytes = image.maxBytes;
  return placeholder;
}

function queryReqKey(ctx) {
  const state = (ctx && ctx.state) || {};
  if (typeof state.req_key === "string" && state.req_key.trim()) return state.req_key.trim();
  if (ctx && ctx.action === "image_to_video") return "jimeng_vgfm_i2v_l20";
  if (ctx && ctx.action === "first_tail_to_video") return "jimeng_i2v_first_tail_v30";
  return "jimeng_vgfm_t2v_l20";
}

function validateSecondsForReqKey(reqKey, seconds) {
  const n = Number(seconds);
  if (isSeedanceReqKey(reqKey)) {
    if (!Number.isInteger(n) || n <= 0 || n > 3600) throw new Error("seconds must be an integer between 1 and 3600");
    return n;
  }
  if (isV3ReqKey(reqKey)) {
    if (n !== 5 && n !== 10) throw new Error("seconds must be 5 or 10");
    return n;
  }
  if (n !== 5) throw new Error("seconds must be 5");
  return n;
}

function decodeImageCount(req, hasInputReferenceFile) {
  if (hasInputReferenceFile) return Math.max(1, Array.isArray(req.images) ? req.images.length : 0);
  if (Array.isArray(req.images) && req.images.length) return req.images.length;
  if (trimmed(req.input_reference) || trimmed(req.image)) return 1;
  return submitImageCount(req);
}

// The body is signed, so it is sent as the text the signature covers.
// Jimeng reports no usage, so the request is the bill: a req_key the plugin
// cannot price is refused before it is sent.
export function buildSubmitRequest(ctx) {
  const req = ctx.requestBody || {};
  const reqKey = submitReqKey(ctx);
  const seedance = isSeedanceReqKey(reqKey);
  const url = endpoint(ctx, "CVSync2AsyncSubmitTask", Boolean(req.vendorBody));
  if (req.vendorBody) {
    const sent = Object.assign({}, req.vendorBody, { req_key: reqKey });
    if (seedance) {
      sent.duration = seedanceSeconds(sent);
      sent.resolution = seedanceResolution(sent);
    } else {
      productForReqKey(reqKey);
      outboundSeconds(req, reqKey);
    }
    const vendorText = JSON.stringify(sent);
    return {
      url: url,
      method: "POST",
      headers: requestHeaders(ctx, "POST", url, vendorText),
      body: vendorText,
      action: actionForImageCount(vendorImageCount(sent)),
    };
  }
  // The host protocols map the model, images and size onto Jimeng's fields;
  // an omitted seed stays Jimeng's random default.
  const metadata = req.metadata || {};
  const images = req.images || [];
  const upstreamModel = trimmed(ctx.upstreamModel || ctx.model || req.model);
  const body = {
    req_key: upstreamModel,
    prompt: req.prompt || undefined,
  };
  const aspectRatio = outboundAspectRatio(req);
  if (aspectRatio) body.aspect_ratio = aspectRatio;
  const seedanceVideo = seedance && seedanceVideoInput(req) === "video";
  if (images.length) {
    if (seedanceVideo && String(images[0]).startsWith("http")) body.video_urls = images;
    else if (String(images[0]).startsWith("http")) body.image_urls = images;
    else body.binary_data_base64 = images.map(filePlaceholder);
  }
  ["req_key", "binary_data_base64", "image_urls", "video_urls", "prompt", "seed", "aspect_ratio", "frames"].forEach(function (key) {
    if (metadata[key] === undefined || metadata[key] === null) return;
    if (key === "aspect_ratio" && !String(metadata[key]).trim()) return;
    body[key] = metadata[key];
  });
  if (seedance) {
    let videoURLs = seedanceRequestURLs(req, "video_urls");
    if (!videoURLs.length) videoURLs = seedanceRequestURLs(req, "referenceVideos");
    if (videoURLs.length) body.video_urls = videoURLs;
    if (!body.video_urls && trimmed(req.video_url || metadata.video_url)) body.video_urls = [trimmed(req.video_url || metadata.video_url)];
    if (!body.video_urls && isLikelyVideoURL(req.input_reference || metadata.input_reference)) {
      body.video_urls = [trimmed(req.input_reference || metadata.input_reference)];
    }
    if (!body.video_urls) {
      const contentVideoURLs = seedanceContentVideoURLs(req);
      if (contentVideoURLs.length) body.video_urls = contentVideoURLs;
    }
    if (!body.image_urls) {
      const imageURLs = seedanceRequestURLs(req, "image_urls");
      const referenceImageURLs = imageURLs.length ? imageURLs : seedanceRequestURLs(req, "referenceImages");
      if (referenceImageURLs.length) body.image_urls = referenceImageURLs;
    }
    const audioURLs = seedanceRequestURLs(req, "audio_urls");
    const referenceAudioURLs = audioURLs.length ? audioURLs : seedanceRequestURLs(req, "referenceAudios");
    if (referenceAudioURLs.length) body.audio_urls = referenceAudioURLs;
  }
  if (Array.isArray(body.binary_data_base64)) body.binary_data_base64 = body.binary_data_base64.map(filePlaceholder);
  const imageCount = vendorImageCount(body) || images.length;
  body.req_key = reqKey;
  if (seedance) {
    body.duration = seedanceSeconds(req);
    body.resolution = seedanceResolution(req);
  } else {
    productForReqKey(reqKey);
    const seconds = outboundSeconds(req, reqKey);
    if (isV3ReqKey(reqKey) && (body.frames === undefined || body.frames === null)) body.frames = seconds === 10 ? 241 : 121;
  }
  if (!isV3ReqKey(reqKey)) delete body.frames;

  const ordered = { req_key: body.req_key };
  if (seedance) ordered.model = upstreamModel;
  if (body.binary_data_base64 && body.binary_data_base64.length) ordered.binary_data_base64 = body.binary_data_base64;
  if (body.image_urls && body.image_urls.length) ordered.image_urls = body.image_urls;
  if (body.video_urls && body.video_urls.length) ordered.video_urls = body.video_urls;
  if (body.audio_urls && body.audio_urls.length) ordered.audio_urls = body.audio_urls;
  if (body.prompt) ordered.prompt = body.prompt;
  if (body.seed !== undefined) ordered.seed = body.seed;
  if (body.aspect_ratio) ordered.aspect_ratio = body.aspect_ratio;
  if (body.frames) ordered.frames = body.frames;
  if (seedance) {
    ordered.duration = body.duration;
    ordered.resolution = body.resolution;
  }
  const bodyText = JSON.stringify(ordered);
  return {
    url: url,
    method: "POST",
    headers: requestHeaders(ctx, "POST", url, bodyText),
    body: bodyText,
    action: actionForImageCount(imageCount),
  };
}

// The query needs the req_key, which is kept in the plugin state.
export function parseSubmitResponse(ctx, resp) {
  const body = resp.body || {};
  const req = ctx.requestBody || {};
  const reqKey = submitReqKey(ctx);
  const state = { req_key: reqKey };
  if (viaGateway(ctx)) state.gatewayRoute = req.vendorBody ? "bearer" : "action";
  if (body.code === 10000) {
    if (!body.data || !body.data.task_id) throw new Error("missing task_id");
    const taskData = req.vendorBody ? body : Object.assign({}, body, { req_key: reqKey });
    return { taskId: body.data.task_id, taskData, state };
  }
  const genericData = body.data && typeof body.data === "object" ? body.data : {};
  const genericTaskId = body.task_id || body.id || genericData.task_id || genericData.id;
  if (!req.vendorBody && genericTaskId && (body.code === undefined || body.code === 0) && !body.error) {
    return {
      taskId: String(genericTaskId),
      taskData: Object.assign({}, body, { req_key: reqKey }),
      state: { req_key: reqKey, protocol: "openai_video" },
    };
  }
  throw new Error(body.message || "jimeng submit failed");
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === "billing_ratios") return null;
  const reqKey = submitReqKey(ctx);
  if (isSeedanceReqKey(reqKey)) {
    const req = ctx.requestBody || {};
    const request = req.vendorBody || req;
    return {
      seconds: seedanceSeconds(request),
      input_video_seconds: seedanceReferenceSeconds(request),
      resolution: seedanceResolution(request),
      video_input: seedanceVideoInput(request),
    };
  }
  return { seconds: outboundSeconds(ctx.requestBody || {}, reqKey), product: productForReqKey(reqKey) };
}

export function buildQueryRequest(ctx) {
  if (ctx.state && ctx.state.protocol === "openai_video") {
    return {
      url: ctx.baseUrl + "/v1/videos/" + encodeURIComponent(ctx.taskId),
      method: "GET",
      headers: { Accept: "application/json", Authorization: "Bearer " + ctx.apiKey },
    };
  }
  const body = JSON.stringify({ req_key: queryReqKey(ctx), task_id: ctx.taskId });
  // Older tasks have no route marker, and some predate req_key state as well.
  const bearerRoute = ctx.state && ctx.state.gatewayRoute === "bearer";
  const url = endpoint(ctx, "CVSync2AsyncGetResult", bearerRoute);
  return { url: url, method: "POST", headers: requestHeaders(ctx, "POST", url, body), body: body };
}

// done only ends the task; the outer code tells success from failure.
export function parseTaskResult(ctx, body) {
  if (ctx && ctx.state && ctx.state.protocol === "openai_video") {
    const status = String(body.status || (body.data && body.data.status) || "").toLowerCase();
    const statusMap = {
      queued: "QUEUED",
      pending: "QUEUED",
      in_progress: "IN_PROGRESS",
      processing: "IN_PROGRESS",
      completed: "SUCCESS",
      succeeded: "SUCCESS",
      failed: "FAILURE",
    };
    const mappedStatus = statusMap[status];
    if (!mappedStatus) return { status: "UNKNOWN", reason: "unrecognized status: " + status };
    const result = { status: mappedStatus, progress: mappedStatus === "SUCCESS" || mappedStatus === "FAILURE" ? "100%" : "50%" };
    if (mappedStatus === "FAILURE") {
      result.reason = (body.error && body.error.message) || body.fail_reason || body.message || "task failed";
    }
    if (mappedStatus === "SUCCESS") {
      const url = genericVideoURL(body);
      if (url) result.url = url;
    }
    return result;
  }
  const data = body.data || {};
  if (body.code !== 10000) {
    return { code: body.code || 0, status: "FAILURE", progress: "100%", reason: body.message || "" };
  }
  if (data.status === "in_queue") {
    const result = { code: 0, status: "QUEUED", progress: "10%", reason: "" };
    if (data.video_url) result.url = data.video_url;
    return result;
  }
  if (data.status === "generating") return { code: 0, status: "IN_PROGRESS", progress: "50%", reason: "" };
  if (data.status === "not_found") return { code: 0, status: "FAILURE", progress: "100%", reason: "the task was not found or has expired" };
  if (data.status === "expired") return { code: 0, status: "FAILURE", progress: "100%", reason: "the task has expired" };
  if (data.status === "done") {
    const result = { code: 0, status: "SUCCESS", progress: "100%", reason: "" };
    if (data.video_url) result.url = data.video_url;
    return result;
  }
  return { code: 0, status: "UNKNOWN", reason: "unrecognized status: " + String(data.status || "") };
}

function genericVideoURL(value) {
  const body = value && typeof value === "object" ? value : {};
  const data = body.data && typeof body.data === "object" ? body.data : {};
  const output = body.output && typeof body.output === "object" ? body.output : {};
  const result = body.result && typeof body.result === "object" ? body.result : {};
  const video = body.video && typeof body.video === "object" ? body.video : {};
  return trimmed(body.video_url || body.url || data.video_url || data.url || output.video_url || output.url || result.video_url || result.url || video.url);
}

function artifactData(ctx) {
  const data = (ctx && ctx.data) || {};
  if (data.data && typeof data.data === "object" && data.data.task_id && Object.prototype.hasOwnProperty.call(data.data, "data")) return data.data.data || {};
  return data;
}

export function listArtifacts(task) {
  const url = genericVideoURL(artifactData(task)) || (artifactData(task).data || {}).video_url;
  const state = task && task.state && typeof task.state === "object" ? task.state : {};
  if (task.status !== "SUCCESS") return [];
  if (String(url || "").trim() || state.protocol === "openai_video") return [{ key: "video", type: "video" }];
  return [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== "video") throw new Error("artifact_not_found");
  if (ctx.state && ctx.state.protocol === "openai_video") {
    return {
      url: ctx.baseUrl + "/v1/videos/" + encodeURIComponent(ctx.upstreamTaskId || ctx.taskId) + "/content",
      method: ctx.clientRequest.method,
      headers: { Accept: "application/json", Authorization: "Bearer " + ctx.apiKey },
    };
  }
  const url = genericVideoURL(artifactData(ctx)) || String((artifactData(ctx).data || {}).video_url || "").trim();
  if (!url) throw new Error("artifact_not_found");
  return { url: url, method: ctx.clientRequest.method, credentialless: true };
}

export function extractUsageOnComplete(task, _result, body) {
  const model = task && (task.upstreamModel || task.model);
  if (!isSeedanceReqKey(model)) return null;
  const payload = body && typeof body === "object" ? body : {};
  const data = payload.data && typeof payload.data === "object" ? payload.data : payload;
  const usage = data.usage && typeof data.usage === "object" ? data.usage : payload.usage && typeof payload.usage === "object" ? payload.usage : {};
  const rawSeconds = usage.output_video_duration ?? usage.output_duration ?? data.output_video_duration ?? data.output_duration ?? data.seconds;
  const seconds = Number(rawSeconds);
  const facts = {};
  if (Number.isFinite(seconds) && seconds > 0) facts.seconds = Math.min(seconds, 3600);
  if (SEEDANCE_BILL_REFERENCE_DURATION) {
    const rawReferenceSeconds =
      usage.input_video_duration ??
      usage.input_seconds ??
      usage.reference_video_duration ??
      usage.reference_video_duration_seconds ??
      data.input_video_duration ??
      data.input_seconds ??
      data.reference_video_duration ??
      data.reference_video_duration_seconds;
    const referenceSeconds = Number(rawReferenceSeconds);
    if (Number.isFinite(referenceSeconds) && referenceSeconds >= 0 && referenceSeconds <= SEEDANCE_MAX_REFERENCE_VIDEO_SECONDS) {
      facts.input_video_seconds = referenceSeconds;
    }
  }
  const rawResolution = data.resolution ?? data.size;
  if (rawResolution !== undefined) facts.resolution = seedanceResolution({ resolution: rawResolution });
  return Object.keys(facts).length ? facts : null;
}

export const protocols = {
  openai_responses: {
    decodeRequest: function (ctx) {
      if (!ctx.body || ctx.body.kind !== "json") throw new Error("JSON body required");
      const req = ctx.body.value;
      if (!req || typeof req !== "object" || Array.isArray(req)) throw new Error("request body must be an object");
      const model = trimmed(req.model);
      if (!model) throw new Error("model is required");
      if (req.input !== undefined && typeof req.input !== "string" && !Array.isArray(req.input)) throw new Error("input must be a string or array");
      if (req.metadata !== undefined && (!req.metadata || typeof req.metadata !== "object" || Array.isArray(req.metadata)))
        throw new Error("metadata must be an object");
      const prompt = responsesInput(req) || trimmed(req.prompt);
      if (!prompt) throw new Error("input is required");
      const metadata = Object.assign({}, req.metadata || {});
      delete metadata.binary_data_base64;
      delete metadata.image_urls;
      delete metadata.images;
      delete metadata.image;
      const requestBody = { model: model, prompt: prompt, metadata: metadata };
      const upstreamModel = trimmed(ctx.upstreamModel || model);
      if (Object.prototype.hasOwnProperty.call(req, "seconds")) requestBody.duration = req.seconds;
      else if (Object.prototype.hasOwnProperty.call(req, "duration")) requestBody.duration = req.duration;
      if (isSeedanceReqKey(upstreamModel) && requestBody.duration !== undefined) {
        requestBody.duration = validateSecondsForReqKey(upstreamModel, requestBody.duration);
      }
      if (Object.prototype.hasOwnProperty.call(req, "resolution")) requestBody.resolution = req.resolution;
      else if (Object.prototype.hasOwnProperty.call(req, "size")) requestBody.size = req.size;
      return { kind: "submit", model: model, action: "text_to_video", requestBody: requestBody };
    },
    renderEvents: function (ctx, task, previousState) {
      const status = String(task.status || "UNKNOWN").toUpperCase();
      const value = Number(String(task.progress || "").replace("%", ""));
      const progress = Number.isFinite(value) && value >= 0 && value <= 100 ? value : null;
      const state = { status: status, progress: progress };
      if (status === "SUCCESS") {
        const text = responsesVideoText(ctx);
        const events = previousState && previousState.status === status ? [] : [{ type: "output", data: text }];
        return { events: events, state: state, done: true };
      }
      if (status === "FAILURE")
        return { events: [{ type: "error", code: "task_failed", message: task.fail_reason || "task failed" }], state: state, done: true };
      if (previousState && previousState.status === status && previousState.progress === progress) return { events: [], state: state, done: false };
      const event = { type: "progress", message: status.toLowerCase() };
      if (progress !== null) event.progress = progress;
      return { events: [event], state: state, done: false };
    },
    renderFinal: function (ctx, _task) {
      return {
        output: [
          {
            type: "message",
            status: "completed",
            role: "assistant",
            content: [{ type: "output_text", text: responsesVideoText(ctx), annotations: [], logprobs: [] }],
          },
        ],
        metadata: { vendor: "jimeng" },
      };
    },
  },
};

const legacyRenderers = {
  openai_video: function (task) {
    const statuses = { NOT_START: "queued", SUBMITTED: "queued", QUEUED: "queued", IN_PROGRESS: "in_progress", SUCCESS: "completed", FAILURE: "failed" };
    const output = {
      id: task.task_id,
      object: "video",
      model: "",
      status: statuses[task.status] || "unknown",
      progress: Number(String(task.progress || "0").replace("%", "")),
      created_at: task.created_at,
    };
    if (task.updated_at) output.completed_at = task.updated_at;
    if (task.data && task.data.code !== 10000) output.error = { message: task.data.message || "", code: String(task.data.code || 0) };
    return output;
  },
};

protocols.openai_video = {
  decodeRequest: function (ctx) {
    if (!ctx.body || (ctx.body.kind !== "json" && ctx.body.kind !== "multipart")) throw new Error("JSON or multipart body required");
    let req;
    let hasInputReferenceFile = false;
    let inputReferenceMimeType = "";
    if (ctx.body.kind === "json") {
      if (!ctx.body.value || Array.isArray(ctx.body.value)) throw new Error("JSON object required");
      req = Object.assign({}, ctx.body.value);
    } else {
      const first = function (name) {
        const values = (ctx.body.fields || {})[name] || [];
        if (values.length > 1) throw new Error(name + " must be provided once");
        return values[0];
      };
      req = {};
      const fields = ctx.body.fields || {};
      for (const name of Object.keys(fields)) {
        req[name] = first(name);
      }
      for (const file of ctx.body.files || []) {
        if (file.field !== "input_reference") throw new Error("unexpected file field: " + file.field);
        if (hasInputReferenceFile) throw new Error("input_reference must be provided once");
        hasInputReferenceFile = true;
        inputReferenceMimeType = String(file.mimeType || file.contentType || "");
      }
      if (req.metadata !== undefined) {
        let parsed;
        try {
          parsed = JSON.parse(req.metadata);
        } catch (e) {
          throw new Error("metadata must be a JSON object string");
        }
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) throw new Error("metadata must be a JSON object string");
        req.metadata = parsed;
      }
      if (req.seconds !== undefined) req.seconds = Number(req.seconds);
      else if (req.duration !== undefined) req.seconds = Number(req.duration);
    }
    if (hasInputReferenceFile) {
      req.images = [{ __fileRef: "request_file:input_reference", encoding: "base64", mimeType: inputReferenceMimeType || undefined, maxBytes: 4928307 }];
    } else {
      const image = trimmed(req.input_reference || req.image);
      if (image && (!Array.isArray(req.images) || req.images.length === 0)) req.images = [image];
    }
    const seconds = req.seconds === undefined ? req.duration : req.seconds;
    if (seconds !== undefined) {
      req.duration = validateSecondsForReqKey(
        convertedReqKey(String(ctx.upstreamModel || ctx.model || req.model || ""), decodeImageCount(req, hasInputReferenceFile)),
        seconds
      );
    }
    // vendorBody carries a native request's own body; clients of this protocol cannot set it.
    delete req.vendorBody;
    return {
      kind: "submit",
      model: ctx.model,
      action: actionForImageCount(decodeImageCount(req, hasInputReferenceFile)),
      requestBody: Object.assign({}, req, { model: ctx.model }),
    };
  },
  render: function (ctx, task) {
    return legacyRenderers.openai_video(task);
  },
};

export const native = {
  decodeLegacyAction,
  renderLegacyTask: function (_ctx, tasks) {
    const task = Array.isArray(tasks) ? tasks[0] : tasks;
    const stored = task && task.data && typeof task.data === "object" ? task.data : {};
    const data = stored.data && typeof stored.data === "object" ? stored.data : {};
    return Object.assign({}, stored, {
      code: stored.code === undefined ? 10000 : stored.code,
      data: Object.assign({}, data, { task_id: task.task_id }),
    });
  },
  submitTask: submitTask,
  // The gateway answers from its last poll and cannot pass req_json, the
  // watermark settings of a live query, to Jimeng.
  getResult: function (ctx) {
    const body = nativeBody(ctx);
    if (typeof body.req_key !== "string" || body.req_key.trim() === "") throw new Error("req_key is required");
    if (typeof body.task_id !== "string" || body.task_id.trim() === "") throw new Error("task_id is required");
    if (body.req_json !== undefined && body.req_json !== null) throw new Error("req_json is not supported");
    return { kind: "query", taskIds: [body.task_id] };
  },
  // Jimeng's create reply.
  taskSubmitted: function (ctx, task) {
    return task.data && typeof task.data === "object" && !Array.isArray(task.data) ? task.data : {};
  },
  // Jimeng's last query reply; the dynamic route passes the queried task in a
  // list. Before the first poll the task holds the create reply, which has no
  // status yet; a task the gateway failed while Jimeng still reported it
  // running reads as an internal error.
  taskResult: function (ctx, tasks) {
    const task = Array.isArray(tasks) ? tasks[0] : tasks;
    const stored = task.data && typeof task.data === "object" && !Array.isArray(task.data) ? task.data : {};
    const data = stored.data && typeof stored.data === "object" ? stored.data : null;
    const running = stored.code === 10000 && !(data && ["done", "not_found", "expired"].includes(data.status));
    if (task.status === "FAILURE" && running)
      return Object.assign({}, stored, { code: 50500, status: 50500, message: task.fail_reason || "Internal Error", data: null });
    if (stored.code === 10000 && !(data && data.status))
      return Object.assign({}, stored, { data: { status: task.status === "IN_PROGRESS" ? "generating" : "in_queue" } });
    return stored;
  },
  // Jimeng reports a task it does not have as not_found with a success code.
  error: function (ctx, error) {
    if (String(ctx.path || "").replace(/\/$/, "") === "/jimeng") return { code: error.httpStatus, message: error.message };
    if (error.httpStatus === 404 && String(ctx.path || "").endsWith("/get_result_v2"))
      return { __status: 200, __body: { code: 10000, data: { status: "not_found" }, message: "Success", request_id: error.requestId || "", status: 10000 } };
    const code = ERROR_CODES[error.httpStatus] || 50500;
    return { code: code, data: null, message: error.message, request_id: error.requestId || "", status: code };
  },
};

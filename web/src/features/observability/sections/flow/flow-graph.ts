import type { TrafficFlowEdge } from '@/lib/api'

export type FlowMetric = 'requests' | 'cost' | 'tokens'
type FlowColumn = 'key' | 'model' | 'upstream'

export type FlowNode = {
  id: string
  column: FlowColumn
  label: string
  sublabel?: string
  requests: number
  failedCount: number
  totalTokens: number
  totalCost: number
  metricValue: number
  share: number
  colorVar: string
  // Original identifiers for deep-link construction.
  downstreamKeyId?: number | null
  model?: string
  siteId?: number | null
  channelId?: number | null
}

type FlowLink = {
  id: string
  sourceId: string
  targetId: string
  stage: 'key-to-model' | 'model-to-upstream'
  requests: number
  failedCount: number
  totalTokens: number
  totalCost: number
  metricValue: number
  share: number
  colorVar: string
  /** Underlying edges that traverse this pair (used for selection highlighting). */
  edgeKeys: Set<string>
}

export type FlowGraph = {
  keys: FlowNode[]
  models: FlowNode[]
  upstreams: FlowNode[]
  links: FlowLink[]
  totalMetric: number
  edgeToNodeIds: Map<string, [string, string, string]>
  nodeToEdgeKeys: Map<string, Set<string>>
}

export type PeerPathSummary = {
  id: string
  counterpartLabel: string
  counterpartColumn: FlowColumn
  requests: number
  failedCount: number
  totalTokens: number
  totalCost: number
  metricValue: number
  share: number
}

// Restrained semantic colors per column instead of a 5-hue rainbow modulo
// cycle across all three columns: normal flows read as cohesive structural
// weight (opacity scales with share), while failed paths stand out in
// `--destructive`.
const COLUMN_COLOR_VAR: Record<FlowColumn, string> = {
  key: 'var(--chart-1)',
  model: 'var(--chart-2)',
  upstream: 'var(--chart-1)',
}

const HEALTHY_LINK_COLOR = 'var(--chart-1)'
const FAILED_LINK_COLOR = 'var(--destructive)'

function safeNonNeg(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0
    ? value
    : 0
}

function getEdgeMetricValue(edge: TrafficFlowEdge, metric: FlowMetric): number {
  if (metric === 'cost') return safeNonNeg(edge.totalCost)
  if (metric === 'tokens') return safeNonNeg(edge.totalTokens)
  return safeNonNeg(edge.requests)
}

function keyNodeId(edge: TrafficFlowEdge): string {
  if (edge.downstreamKeyId != null && edge.downstreamKeyId > 0) {
    return `key:${edge.downstreamKeyId}`
  }
  const name = edge.downstreamKeyName?.trim()
  if (name) return `key:name:${name}`
  return 'key:unassigned'
}

function modelNodeId(edge: TrafficFlowEdge): string {
  const name = edge.model?.trim()
  return name ? `model:${name}` : 'model:unknown'
}

function upstreamNodeId(edge: TrafficFlowEdge): string {
  const sitePart =
    edge.siteId != null && edge.siteId > 0 ? `s${edge.siteId}` : 's0'
  const channelPart =
    edge.channelId != null && edge.channelId > 0 ? `c${edge.channelId}` : 'c0'
  if (sitePart === 's0' && channelPart === 'c0') {
    const siteName = edge.siteName?.trim()
    return siteName ? `upstream:name:${siteName}` : 'upstream:unassigned'
  }
  return `upstream:${sitePart}:${channelPart}`
}

export function buildFlowGraph(
  edges: TrafficFlowEdge[],
  metric: FlowMetric,
  labels: {
    unassignedKey: string
    unknownModel: string
    unassignedUpstream: string
    channelPrefix: string
    sitePrefix: string
  }
): FlowGraph {
  const keyMap = new Map<string, FlowNode>()
  const modelMap = new Map<string, FlowNode>()
  const upstreamMap = new Map<string, FlowNode>()
  const linkMap = new Map<string, FlowLink>()
  const edgeToNodeIds = new Map<string, [string, string, string]>()
  const nodeToEdgeKeys = new Map<string, Set<string>>()

  const registerEdgeOnNode = (nodeId: string, edgeKey: string) => {
    let set = nodeToEdgeKeys.get(nodeId)
    if (!set) {
      set = new Set<string>()
      nodeToEdgeKeys.set(nodeId, set)
    }
    set.add(edgeKey)
  }

  let totalMetric = 0

  edges.forEach((edge, index) => {
    const reqs = safeNonNeg(edge.requests)
    const failed = safeNonNeg(edge.failedCount)
    const tokens = safeNonNeg(edge.totalTokens)
    const cost = safeNonNeg(edge.totalCost)
    const value = getEdgeMetricValue(edge, metric)
    totalMetric += value

    const kId = keyNodeId(edge)
    const mId = modelNodeId(edge)
    const uId = upstreamNodeId(edge)
    const edgeKey = `${index}:${kId}|${mId}|${uId}`

    edgeToNodeIds.set(edgeKey, [kId, mId, uId])
    registerEdgeOnNode(kId, edgeKey)
    registerEdgeOnNode(mId, edgeKey)
    registerEdgeOnNode(uId, edgeKey)

    // Key node
    const existingKey = keyMap.get(kId)
    if (existingKey) {
      existingKey.requests += reqs
      existingKey.failedCount += failed
      existingKey.totalTokens += tokens
      existingKey.totalCost += cost
      existingKey.metricValue += value
    } else {
      const name = edge.downstreamKeyName?.trim()
      const label =
        name ||
        (edge.downstreamKeyId != null && edge.downstreamKeyId > 0
          ? `#${edge.downstreamKeyId}`
          : labels.unassignedKey)
      const sublabel =
        name && edge.downstreamKeyId != null && edge.downstreamKeyId > 0
          ? `#${edge.downstreamKeyId}`
          : undefined
      keyMap.set(kId, {
        id: kId,
        column: 'key',
        label,
        sublabel,
        requests: reqs,
        failedCount: failed,
        totalTokens: tokens,
        totalCost: cost,
        metricValue: value,
        share: 0,
        colorVar: COLUMN_COLOR_VAR.key,
        downstreamKeyId: edge.downstreamKeyId,
      })
    }

    // Model node
    const existingModel = modelMap.get(mId)
    if (existingModel) {
      existingModel.requests += reqs
      existingModel.failedCount += failed
      existingModel.totalTokens += tokens
      existingModel.totalCost += cost
      existingModel.metricValue += value
    } else {
      const modelName = edge.model?.trim()
      modelMap.set(mId, {
        id: mId,
        column: 'model',
        label: modelName || labels.unknownModel,
        requests: reqs,
        failedCount: failed,
        totalTokens: tokens,
        totalCost: cost,
        metricValue: value,
        share: 0,
        colorVar: COLUMN_COLOR_VAR.model,
        model: modelName || undefined,
      })
    }

    // Upstream node (site + optional channel)
    const existingUpstream = upstreamMap.get(uId)
    if (existingUpstream) {
      existingUpstream.requests += reqs
      existingUpstream.failedCount += failed
      existingUpstream.totalTokens += tokens
      existingUpstream.totalCost += cost
      existingUpstream.metricValue += value
    } else {
      const siteName = edge.siteName?.trim()
      let label = labels.unassignedUpstream
      if (siteName) {
        label = siteName
      } else if (edge.siteId != null && edge.siteId > 0) {
        label = `${labels.sitePrefix}${edge.siteId}`
      } else if (edge.channelId != null && edge.channelId > 0) {
        label = `${labels.channelPrefix}${edge.channelId}`
      }
      const sublabel =
        edge.channelId != null &&
        edge.channelId > 0 &&
        label !== `${labels.channelPrefix}${edge.channelId}`
          ? `${labels.channelPrefix}${edge.channelId}`
          : undefined
      upstreamMap.set(uId, {
        id: uId,
        column: 'upstream',
        label,
        sublabel,
        requests: reqs,
        failedCount: failed,
        totalTokens: tokens,
        totalCost: cost,
        metricValue: value,
        share: 0,
        colorVar: COLUMN_COLOR_VAR.upstream,
        siteId: edge.siteId,
        channelId: edge.channelId,
      })
    }

    // Links: key -> model, model -> upstream
    const addLink = (
      sourceId: string,
      targetId: string,
      stage: FlowLink['stage']
    ) => {
      const id = `${sourceId}=>${targetId}`
      const existing = linkMap.get(id)
      if (existing) {
        existing.requests += reqs
        existing.failedCount += failed
        existing.totalTokens += tokens
        existing.totalCost += cost
        existing.metricValue += value
        existing.edgeKeys.add(edgeKey)
      } else {
        linkMap.set(id, {
          id,
          sourceId,
          targetId,
          stage,
          requests: reqs,
          failedCount: failed,
          totalTokens: tokens,
          totalCost: cost,
          metricValue: value,
          share: 0,
          colorVar: HEALTHY_LINK_COLOR,
          edgeKeys: new Set([edgeKey]),
        })
      }
    }

    addLink(kId, mId, 'key-to-model')
    addLink(mId, uId, 'model-to-upstream')
  })

  const sortAndColor = (nodes: FlowNode[]) => {
    nodes.sort(
      (a, b) =>
        b.metricValue - a.metricValue ||
        b.requests - a.requests ||
        a.label.localeCompare(b.label)
    )
    const denom =
      totalMetric > 0
        ? totalMetric
        : nodes.reduce((sum, item) => sum + item.requests, 0)
    nodes.forEach((node) => {
      node.colorVar =
        node.failedCount > 0 && node.failedCount >= node.requests
          ? FAILED_LINK_COLOR
          : COLUMN_COLOR_VAR[node.column]
      node.share =
        denom > 0
          ? (totalMetric > 0 ? node.metricValue : node.requests) / denom
          : 0
    })
    return nodes
  }

  const keys = sortAndColor([...keyMap.values()])
  const models = sortAndColor([...modelMap.values()])
  const upstreams = sortAndColor([...upstreamMap.values()])

  const totalRequests = keys.reduce((sum, item) => sum + item.requests, 0)
  const linkDenom = totalMetric > 0 ? totalMetric : totalRequests

  const links = [...linkMap.values()].map((link) => {
    const share =
      linkDenom > 0
        ? (totalMetric > 0 ? link.metricValue : link.requests) / linkDenom
        : 0
    return {
      ...link,
      share,
      colorVar: link.failedCount > 0 ? FAILED_LINK_COLOR : HEALTHY_LINK_COLOR,
    }
  })
  links.sort((a, b) => b.metricValue - a.metricValue || b.requests - a.requests)

  return {
    keys,
    models,
    upstreams,
    links,
    totalMetric,
    edgeToNodeIds,
    nodeToEdgeKeys,
  }
}

export function resolveSelectionHighlight(
  graph: FlowGraph,
  activeNodeId: string | null
): {
  highlightedNodes: Set<string> | null
  highlightedLinks: Set<string> | null
  matchingEdgeCount: number
} {
  if (!activeNodeId) {
    return {
      highlightedNodes: null,
      highlightedLinks: null,
      matchingEdgeCount: graph.edgeToNodeIds.size,
    }
  }
  const activeEdges = graph.nodeToEdgeKeys.get(activeNodeId)
  if (!activeEdges || activeEdges.size === 0) {
    return {
      highlightedNodes: new Set([activeNodeId]),
      highlightedLinks: new Set(),
      matchingEdgeCount: 0,
    }
  }

  const highlightedNodes = new Set<string>([activeNodeId])
  for (const edgeKey of activeEdges) {
    const triple = graph.edgeToNodeIds.get(edgeKey)
    if (!triple) continue
    highlightedNodes.add(triple[0])
    highlightedNodes.add(triple[1])
    highlightedNodes.add(triple[2])
  }

  const highlightedLinks = new Set<string>()
  for (const link of graph.links) {
    for (const edgeKey of link.edgeKeys) {
      if (activeEdges.has(edgeKey)) {
        highlightedLinks.add(link.id)
        break
      }
    }
  }

  return {
    highlightedNodes,
    highlightedLinks,
    matchingEdgeCount: activeEdges.size,
  }
}

/**
 * Top connected peer links for a locked node so operators can inspect the
 * highest-volume counterparts without leaving the topology card.
 */
export function resolveTopPeerPaths(
  graph: FlowGraph,
  selectedNode: FlowNode | null,
  limit = 4
): PeerPathSummary[] {
  if (!selectedNode) return []
  const nodeById = new Map<string, FlowNode>()
  for (const node of [...graph.keys, ...graph.models, ...graph.upstreams]) {
    nodeById.set(node.id, node)
  }

  const denom =
    selectedNode.metricValue > 0
      ? selectedNode.metricValue
      : selectedNode.requests

  return graph.links
    .filter(
      (link) =>
        link.sourceId === selectedNode.id || link.targetId === selectedNode.id
    )
    .map((link) => {
      const peerId =
        link.sourceId === selectedNode.id ? link.targetId : link.sourceId
      const peer = nodeById.get(peerId)
      if (!peer) return null
      const peerLabel = peer.sublabel
        ? `${peer.label} ${peer.sublabel}`
        : peer.label
      const numer =
        selectedNode.metricValue > 0 ? link.metricValue : link.requests
      return {
        id: link.id,
        counterpartLabel: peerLabel,
        counterpartColumn: peer.column,
        requests: link.requests,
        failedCount: link.failedCount,
        totalTokens: link.totalTokens,
        totalCost: link.totalCost,
        metricValue: link.metricValue,
        share: denom > 0 ? numer / denom : 0,
      }
    })
    .filter((item): item is PeerPathSummary => item !== null)
    .sort((a, b) => b.metricValue - a.metricValue || b.requests - a.requests)
    .slice(0, limit)
}

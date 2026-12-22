import RecordDeleteButton from "./RecordDeleteButton.jsx";
import { AssetScopeSummary } from "./AssetScopeField.jsx";
import {
  recordCode as businessCode,
  pathNumberKey,
  nodeNumberKind,
} from "./numbering.js";
import { functionCatalog, recordLabel } from "./tara-guidance.js";
import React, { useEffect, useState, useRef } from "react";
import {
  Alert,
  Button,
  Card,
  Col,
  Descriptions,
  Drawer,
  Empty,
  Form,
  Image,
  Input,
  InputNumber,
  Row,
  Select,
  Space,
  Statistic,
  Table,
  Tabs,
  Tag,
  Typography,
  Upload,
} from "antd";
import {
  UploadOutlined,
  DownloadOutlined,
  PlusOutlined,
} from "@ant-design/icons";
import { PageTitle, useWorkbench } from "./Workbench.jsx";
import {
  apiRoot,
  properties,
  propOptions,
  request,
  treatments,
} from "./api.js";
import { effectiveMethod } from "./method-config.js";
const { Text } = Typography;
const pagination = {
  defaultPageSize: 10,
  showSizeChanger: true,
  showTotal: (n) => `共 ${n} 条`,
};
const code = (ws, r) => {
  if (r.source_code && !r.source_code.startsWith("TPL:")) return r.source_code;
  if (
    r.scenario_id &&
    r.id &&
    (ws.scenarios.find((s) => s.id === r.scenario_id)?.paths || []).some(
      (p) => p.id === r.id,
    )
  )
    return businessCode(ws, "path", pathNumberKey(r.scenario_id, r.id));
  for (const [collection, kind] of [
    ["assets", "asset"],
    ["damage_scenarios", "damage"],
    ["security_goals", "goal"],
    ["scenarios", "scenario"],
    ["requirements", "requirement"],
  ])
    if (ws[collection]?.some((x) => x.id === r.id))
      return businessCode(ws, kind, r.id);
  return r.id;
};
const joined = (values) => (values || []).join("、") || "—";
const propsText = (values) =>
  joined((values || []).map((v) => properties[v] || v));
const factors = [
  ["elapsed_time", "ET · 所需时间"],
  ["expertise", "Ex · 专业知识"],
  ["knowledge", "KoI · 对相关项的了解"],
  ["opportunity", "WoO · 机会窗口"],
  ["equipment", "Eq · 设备"],
];
const col = (title, key, width = 240, render) => ({
  title,
  dataIndex: key,
  key: `${key}-${title}`,
  width,
  render: render || ((v) => v || "—"),
});
function Records({ rows, columns, onEdit, deleteKind }) {
  return (
    <Table
      rowKey={(r) => r.id || r.scenario_id}
      dataSource={rows || []}
      columns={[
        ...columns,
        ...(onEdit || deleteKind
          ? [
              {
                title: "操作",
                key: "edit",
                width: deleteKind ? 150 : 80,
                fixed: "right",
                render: (_, r) => (
                  <Space size={0}>
                    {onEdit && (
                      <Button type="link" onClick={() => onEdit(r)}>
                        编辑
                      </Button>
                    )}
                    {deleteKind && (
                      <RecordDeleteButton kind={deleteKind} record={r} />
                    )}
                  </Space>
                ),
              },
            ]
          : []),
      ]}
      pagination={pagination}
      scroll={{
        x:
          columns.reduce((s, c) => s + (c.width || 240), 0) +
          (deleteKind ? 150 : onEdit ? 80 : 0),
      }}
      size="small"
    />
  );
}
export function ProductEditor({ record, onClose }) {
  const { ws, save, message } = useWorkbench(),
    [form] = Form.useForm(),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const required = [{ required: true, message: "请填写此项" }];
  useEffect(() => {
    form.resetFields();
    form.setFieldsValue(record || { scenario_ids: [] });
  }, [record]);
  const submit = async () => {
    try {
      const v = await form.validateFields();
      setBusy(true);
      setError("");
      await save("record-goal", { ...(record ? { id: record.id } : {}), ...v });
      message.success("安全目标已保存");
      onClose();
    } catch (e) {
      if (!e.errorFields) setError(e.message);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Drawer
      open
      title="安全目标"
      size={720}
      onClose={() => !busy && onClose()}
      extra={
        <Button type="primary" loading={busy} onClick={submit}>
          保存
        </Button>
      }
    >
      {error && <Alert type="error" title={error} showIcon />}
      <Form form={form} layout="vertical">
        <Form.Item name="source_code" label="业务编号">
          <Input maxLength={100} />
        </Form.Item>
        <Form.Item name="statement" label="安全目标" rules={required}>
          <Input.TextArea rows={5} />
        </Form.Item>
        <Form.Item
          name="scenario_ids"
          label="关联威胁场景"
          rules={[
            {
              required: true,
              type: "array",
              min: 1,
              message: "请选择关联威胁场景",
            },
          ]}
        >
          <Select
            mode="multiple"
            showSearch
            optionFilterProp="label"
            options={ws.scenarios.map((s) => ({
              value: s.id,
              label: `${s.source_code || businessCode(ws, "scenario", s.id)} · ${s.title}`,
            }))}
          />
        </Form.Item>
        <Form.Item name="cal" label="CAL（按项目适用性确定）">
          <InputNumber min={1} max={4} precision={0} />
        </Form.Item>
        <Form.Item name="theme" label="控制主题">
          <Input />
        </Form.Item>
      </Form>
    </Drawer>
  );
}

function OriginalSheets({ workspaceId, source }) {
  const [selected, setSelected] = useState(source.sheets[0]?.name);
  const sheet =
    source.sheets.find((s) => s.name === selected) || source.sheets[0];
  if (!sheet) return <Empty />;
  const width = Math.max(...sheet.rows.map((r) => r.length), 1);
  const letter = (i) => {
    let out = "";
    for (i++; i; i = Math.floor((i - 1) / 26))
      out = String.fromCharCode(65 + ((i - 1) % 26)) + out;
    return out;
  };
  return (
    <Space orientation="vertical" size="middle" style={{ width: "100%" }}>
      <Space wrap>
        <Select
          aria-label="选择原始表页"
          value={sheet.name}
          onChange={setSelected}
          style={{ minWidth: 280 }}
          options={source.sheets.map((s, i) => ({
            value: s.name,
            label: `${i + 1}. ${s.name}`,
          }))}
        />
        <Text type="secondary">
          原表只读 · {source.sheets.length} 个表页 ·
          保留合并范围和公式记录；原始排版见源文件。
        </Text>
      </Space>
      <Table
        size="small"
        rowKey="row"
        pagination={false}
        scroll={{ x: 60 + width * 230, y: 620 }}
        dataSource={sheet.rows.map((values, i) => ({ row: i + 1, values }))}
        columns={[
          { title: "行", dataIndex: "row", width: 60, fixed: "left" },
          ...Array.from({ length: width }, (_, i) => ({
            title: letter(i),
            key: i,
            width: 230,
            render: (_, r) => (
              <div style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
                {r.values[i] || ""}
              </div>
            ),
          })),
        ]}
      />
      {sheet.name === "数据流图与数据流" &&
        source.images?.map((_, i) => (
          <Card key={i} title="源工作簿中的数据流图">
            <Image
              alt="源工作簿数据流图"
              src={`${apiRoot}/workspaces/${encodeURIComponent(workspaceId)}/tara-imports/${encodeURIComponent(source.id)}/images/${i}`}
            />
          </Card>
        ))}
    </Space>
  );
}
export default function TaraProducts() {
  const { ws, review, save, setEditor, message } = useWorkbench();
  const previewAttempt = useRef(0);
  const [payload, setPayload] = useState(null),
    [preview, setPreview] = useState(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [editing, setEditing] = useState(null);
  useEffect(() => {
    previewAttempt.current++;
    setPayload(null);
    setPreview(null);
    setError("");
    setBusy(false);
    setEditing(null);
  }, [ws.id]);
  const source = ws.tara_import;
  const linkText = (collection, values) =>
    (values || [])
      .map((id) => {
        const r = (ws[collection] || []).find((r) => r.id === id);
        return r
          ? recordLabel({ ...r, display_code: code(ws, r) })
          : id + " · 引用内容缺失";
      })
      .join("；");
  const functionText = (values) =>
    (values || [])
      .map((id) => {
        const f = functionCatalog(ws).find((f) => f.id === id);
        return f
          ? `${id} · ${f.name}${f.group ? "（范围定义）" : ""}`
          : `${id} · 功能内容待补充`;
      })
      .join("；");
  const canImport =
    !source &&
    ![
      ws.assets,
      ws.scenarios,
      ws.requirements,
      ws.evidence,
      ws.baselines,
      ws.damage_scenarios,
      ws.security_goals,
      ws.decisions,
    ].some((a) => a?.length);
  const inspect = async (file) => {
    const attempt = ++previewAttempt.current;
    setBusy(true);
    setError("");
    setPreview(null);
    setPayload(null);
    try {
      if (file.size > 1400000) throw new Error("当前导入上限为 1.4 MB");
      const content = await new Promise((resolve, reject) => {
        const r = new FileReader();
        r.onload = () => resolve(r.result.split(",")[1]);
        r.onerror = reject;
        r.readAsDataURL(file);
      });
      const p = { filename: file.name, content_base64: content };
      const result = await request(
        `/workspaces/${encodeURIComponent(ws.id)}/tara-import-previews`,
        { method: "POST", body: JSON.stringify(p) },
      );
      if (attempt !== previewAttempt.current) return false;
      setPayload(p);
      setPreview(result);
    } catch (e) {
      if (attempt === previewAttempt.current)
        setError(e.message || "文件读取失败");
    } finally {
      if (attempt === previewAttempt.current) setBusy(false);
    }
    return false;
  };
  const apply = async () => {
    setBusy(true);
    try {
      await save("import-tara", payload);
      setPreview(null);
      setPayload(null);
      message.success("完整 TARA 已导入，原表已归档");
    } catch (e) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  };
  const edit = (kind) => (row) =>
    setEditor({ kind, id: row.id || row.scenario_id });
  const pathRows = ws.scenarios.flatMap((s) =>
    (s.paths || []).map((p) => ({ ...p, scenario_id: s.id })),
  );
  const method = effectiveMethod(ws.method);
  const baseCode = col("编号", "id", 110, (_, r) => code(ws, r));
  const metrics = [
    ["资产", ws.assets.length],
    ["损害场景", ws.damage_scenarios?.length || 0],
    ["威胁场景", ws.scenarios.length],
    ["攻击路径", pathRows.length],
    ["安全目标", ws.security_goals?.length || 0],
    ["安全需求", ws.requirements.length],
  ];
  return (
    <>
      <PageTitle
        title="TARA 工作产品"
        description="从资产、损害场景追溯到威胁、攻击路径、安全目标与需求；保留来源，持续维护。"
        extra={
          source && (
            <Button
              icon={<DownloadOutlined />}
              href={`${apiRoot}/workspaces/${encodeURIComponent(ws.id)}/tara-imports/${encodeURIComponent(source.id)}/source`}
            >
              下载原始 Excel
            </Button>
          )
        }
      />
      {error && (
        <Alert type="error" title={error} showIcon className="section-card" />
      )}
      {!source && (
        <Card className="section-card" title="完整导入 TARA 工作簿">
          <Space orientation="vertical">
            <Text>
              支持约定的中文 TARA
              表结构：核对关联关系和算法后，将工作产品写入平台，并保留全部原表与原始文件。适配版本：tara-chinese-v1。
            </Text>
            {!canImport && (
              <Alert
                type="info"
                title="请在空白项目导入，以保留当前项目的已有分析。"
              />
            )}
            <Upload
              accept=".xlsx"
              beforeUpload={inspect}
              showUploadList={false}
              disabled={!canImport || busy}
            >
              <Button
                icon={<UploadOutlined />}
                loading={busy}
                disabled={!canImport}
              >
                选择 Excel 并核对
              </Button>
            </Upload>
            {preview && (
              <>
                <Descriptions
                  size="small"
                  column={3}
                  items={[
                    ["表页", preview.sheets],
                    ["资产", preview.assets],
                    ["损害", preview.damages],
                    ["威胁", preview.scenarios],
                    ["路径", preview.paths],
                    ["目标", preview.goals],
                    ["需求", preview.requirements],
                  ].map(([label, children]) => ({
                    key: label,
                    label,
                    children,
                  }))}
                />
                <Alert
                  type="success"
                  title="字段、关联关系及计算结果核对通过"
                  description="导入采用工作簿中的评估方法。残余风险记为目标值，验证与签署待完成。"
                />
                <Button type="primary" loading={busy} onClick={apply}>
                  导入到当前项目
                </Button>
              </>
            )}
          </Space>
        </Card>
      )}
      <Row gutter={[12, 12]} className="section-card">
        {metrics.map(([title, value]) => (
          <Col xs={12} xl={4} key={title}>
            <Card size="small">
              <Statistic title={title} value={value} />
            </Card>
          </Col>
        ))}
      </Row>
      {source && (
        <Alert
          className="section-card"
          type="info"
          showIcon
          title={`${source.filename} · ${source.sheets.length} 个原始表页已保留`}
          description="工作产品支持编辑，来源表页保留为只读快照。残余风险为待验证目标，负责人和签署信息按实际情况补充。资产沿用导入清单。"
        />
      )}
      <Card>
        <Tabs
          items={[
            {
              key: "assets",
              label: "资产",
              children: (
                <Records
                  rows={ws.assets}
                  deleteKind="asset"
                  onEdit={edit("asset")}
                  columns={[
                    baseCode,
                    col("资产", "name"),
                    col("类型", "asset_type", 120),
                    col("分组", "group", 120),
                    col("关联功能", "function_refs", 300, functionText),
                    col("安全属性与范围", "properties", 300, (_, asset) => (
                      <AssetScopeSummary asset={asset} />
                    )),
                    col(
                      "DFD 关联",
                      "node_ids",
                      240,
                      (ids) =>
                        (ids || [])
                          .map((id) => {
                            const node = ws.architecture.nodes.find(
                              (n) => n.id === id,
                            );
                            return node
                              ? `${businessCode(ws, nodeNumberKind(node), id)} · ${node.name}`
                              : "来源已移除";
                          })
                          .join("；") || "—",
                    ),
                  ]}
                />
              ),
            },
            {
              key: "damages",
              label: "损害场景",
              children: (
                <>
                  <Button
                    icon={<PlusOutlined />}
                    onClick={() => setEditor({ kind: "damage" })}
                  >
                    新增损害场景
                  </Button>
                  <Records
                    rows={ws.damage_scenarios}
                    deleteKind="damage"
                    onEdit={(record) =>
                      setEditor({ kind: "damage", id: record.id })
                    }
                    columns={[
                      baseCode,
                      col("损害场景", "description", 300),
                      col("后果", "consequence", 300),
                      col("关联资产", "asset_ids", 300, (v) =>
                        linkText("assets", v),
                      ),
                      col("功能", "function_refs", 300, functionText),
                      col("受损属性", "properties", 200, propsText),
                      col("SFOP 原始取值", "impact", 180, (v) =>
                        ["safety", "financial", "operational", "privacy"]
                          .map(
                            (k) =>
                              (method.impact_aggregation === "coefficient_bands"
                                ? method.impact_scale?.[v[k]]
                                : v[k]) ?? "待评定",
                          )
                          .join(" / "),
                      ),
                      col("评级依据", "impact", 280, (v) => v.rationale),
                    ]}
                  />
                </>
              ),
            },
            {
              key: "threats",
              label: "威胁场景",
              children: (
                <Records
                  rows={ws.scenarios}
                  deleteKind="scenario"
                  onEdit={edit("scenario")}
                  columns={[
                    baseCode,
                    col("威胁描述", "threat", 360),
                    col("攻击原因", "cause", 260),
                    col("STRIDE", "stride", 140),
                    col("受损属性", "properties", 240, (v, r) =>
                      propsText(v || [r.property]),
                    ),
                    col("资产", "asset_ids", 220, (v, r) =>
                      linkText("assets", v || [r.asset_id]),
                    ),
                    col("损害场景", "damage_ids", 300, (v) =>
                      linkText("damage_scenarios", v),
                    ),
                    col("攻击路径", "paths", 220, (v, scenario) =>
                      joined(
                        v.map((path) =>
                          code(ws, { ...path, scenario_id: scenario.id }),
                        ),
                      ),
                    ),
                  ]}
                />
              ),
            },
            {
              key: "paths",
              label: "攻击路径",
              children: (
                <Records
                  rows={pathRows}
                  onEdit={(p) =>
                    setEditor({
                      kind: "scenario",
                      id: p.scenario_id,
                      step: "path",
                      pathId: p.id,
                    })
                  }
                  columns={[
                    baseCode,
                    col("威胁", "scenario_id", 280, (v) =>
                      linkText("scenarios", [v]),
                    ),
                    col("攻击者", "actor", 180),
                    col("向量", "vector", 180),
                    col("攻击步骤", "steps", 420),
                    ...factors.map(([key, label]) =>
                      col(
                        label,
                        `factor_${key}`,
                        140,
                        (_, r) => r.potential?.[key] ?? "—",
                      ),
                    ),
                    col("AP 总值", "potential", 100, (v) =>
                      v ? Object.values(v).reduce((a, b) => a + b, 0) : "—",
                    ),
                    col(
                      "可行性",
                      "feasibility",
                      110,
                      (v) =>
                        method.feasibility_levels[v - 1]?.label || "待评级",
                    ),
                  ]}
                />
              ),
            },
            {
              key: "decisions",
              label: "处置与接受条件",
              children: (
                <Records
                  rows={ws.decisions.map((d) => {
                    const ev = review.evaluations.find(
                      (e) => e.scenario_id === d.scenario_id,
                    );
                    return {
                      ...d,
                      residual_status: ev?.decision_stale
                        ? "stale"
                        : ev?.residual_status || d.residual_status,
                    };
                  })}
                  onEdit={edit("decision")}
                  columns={[
                    col("威胁", "scenario_id", 280, (v) =>
                      linkText("scenarios", [v]),
                    ),
                    col("处置", "treatment", 110, (v) => treatments[v]),
                    col("控制措施", "controls", 380),
                    col("目标", "goal_ids", 180, joined),
                    col("CAL", "cal", 70),
                    col("残余依据", "residual_rationale", 380),
                    col("残余状态", "residual_status", 150, (v) => (
                      <Tag
                        color={
                          v === "target" || v === "stale" ? "orange" : undefined
                        }
                      >
                        {v === "target"
                          ? "设计目标 · 待验证"
                          : v === "stale"
                            ? "依据变化 · 待复核"
                            : v === "validated"
                              ? "已确认"
                              : "待评审"}
                      </Tag>
                    )),
                    col("接受条件", "acceptance", 220),
                    col("客户确认", "customer_confirmation", 180),
                    col("确认日期", "confirmed_at", 130),
                    col("声明人", "declarant", 140),
                  ]}
                />
              ),
            },
            {
              key: "goals",
              label: "安全目标",
              children: (
                <>
                  <Button
                    icon={<PlusOutlined />}
                    onClick={() => setEditing({ kind: "goal" })}
                  >
                    新增安全目标
                  </Button>
                  <Records
                    rows={ws.security_goals}
                    deleteKind="goal"
                    onEdit={(record) => setEditing({ kind: "goal", record })}
                    columns={[
                      baseCode,
                      col("目标内容", "statement", 480),
                      col("关联威胁", "scenario_ids", 300, (v) =>
                        linkText("scenarios", v),
                      ),
                      col("CAL", "cal", 80),
                      col("控制主题", "theme", 240),
                    ]}
                  />
                </>
              ),
            },
            {
              key: "requirements",
              label: "安全需求",
              children: (
                <Records
                  rows={ws.requirements}
                  deleteKind="requirement"
                  onEdit={edit("requirement")}
                  columns={[
                    baseCode,
                    col("所属目标", "goal_ids", 160, joined),
                    col("需求内容", "statement", 420),
                    col("验证方法", "verification", 340),
                    col("专业分配", "allocation", 150),
                    col("CAL", "cal", 80),
                    col("客户需求编号", "customer_refs", 200, joined),
                    col("关联威胁", "scenario_ids", 260, (v, r) =>
                      joined(v || [r.scenario_id]),
                    ),
                  ]}
                />
              ),
            },
            ...(source
              ? [
                  {
                    key: "source",
                    label: `全部原表 (${source.sheets.length})`,
                    children: (
                      <OriginalSheets workspaceId={ws.id} source={source} />
                    ),
                  },
                  {
                    key: "checks",
                    label: "导入核对",
                    children: (
                      <>
                        <Descriptions
                          column={1}
                          items={[
                            {
                              key: "hash",
                              label: "来源 SHA-256",
                              children: <Text copyable>{source.sha256}</Text>,
                            },
                            {
                              key: "profile",
                              label: "适配版本",
                              children: source.profile,
                            },
                          ]}
                        />
                        <Alert
                          type="success"
                          title="SFOP、攻击潜力、初始风险与残余目标风险已逐条核对一致"
                          className="section-card"
                        />
                        <Table
                          rowKey={(_, i) => i}
                          size="small"
                          pagination={pagination}
                          dataSource={source.diagnostics || []}
                          columns={Object.keys(
                            source.diagnostics?.[0] || {},
                          ).map((k) =>
                            col(k, k, 180, (v) =>
                              typeof v === "object"
                                ? JSON.stringify(v)
                                : String(v ?? ""),
                            ),
                          )}
                        />
                      </>
                    ),
                  },
                ]
              : []),
          ]}
        />
      </Card>
      {editing && (
        <ProductEditor {...editing} onClose={() => setEditing(null)} />
      )}
    </>
  );
}

export function SecurityGoalsPanel() {
  const { ws } = useWorkbench();
  const [editing, setEditing] = useState(null);
  return (
    <Card
      title="网络安全目标"
      extra={
        <Button
          disabled={!ws.scenarios.length || ws.access_role === "viewer"}
          onClick={() => setEditing({})}
        >
          新增安全目标
        </Button>
      }
    >
      <Alert
        type="info"
        className="section-card"
        title="降低风险应定义安全目标，再分解并分配安全需求"
        description="目标关联威胁场景；需求关联目标和分配对象。CAL 按项目适用性确定，不预填等级。"
      />
      <Records
        rows={ws.security_goals || []}
        deleteKind="goal"
        columns={[
          {
            title: "编号",
            width: 130,
            render: (_, r) => r.source_code || businessCode(ws, "goal", r.id),
          },
          col("目标", "statement", 400),
          {
            title: "关联威胁",
            width: 350,
            render: (_, r) =>
              (r.scenario_ids || [])
                .map((id) => {
                  const s = ws.scenarios.find((s) => s.id === id);
                  return s
                    ? `${s.source_code || businessCode(ws, "scenario", s.id)} · ${s.title}`
                    : id;
                })
                .join("；"),
          },
          col("CAL", "cal", 100),
          col("控制主题", "theme", 180),
        ]}
        onEdit={ws.access_role !== "viewer" ? setEditing : undefined}
      />
      {editing && (
        <ProductEditor
          record={editing.id ? editing : null}
          onClose={() => setEditing(null)}
        />
      )}
    </Card>
  );
}

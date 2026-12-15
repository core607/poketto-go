import Shell from "@/components/Shell";
import { Suspense } from "react";
type Params = { params: Promise<{ path?: string[] }> };
const names: Record<string, string> = {
  discover: "发现",
  welcome: "欢迎来到 Poketto",
  mine: "我的内容",
  profile: "编辑主页",
  authors: "创作者",
  login: "登录",
  register: "注册",
  steam: "游戏展柜",
  game: "游戏相关作品",
  options: "偏好设置",
  agents: "连接我的 AI",
  inbox: "消息",
  following: "关注",
  saved: "收藏",
  notes: "我的笔记",
  create: "创作",
  publish: "发布预览",
  search: "搜索",
  world: "个人名片",
  u: "个人主页",
  p: "作品",
  topic: "坐慢车去看海",
  edition: "今日精选",
  album: "我的相册",
  guide: "使用指南",
};
export async function generateMetadata({ params }: Params) {
  const [route = "discover"] = (await params).path ?? [];
  return { title: names[route] ?? "Poketto" };
}
export default async function Page({ params }: Params) {
  const path = (await params).path ?? ["discover"];
  return (
    <Suspense fallback={<div className="pub-loading">正在打开…</div>}>
      <Shell path={path} />
    </Suspense>
  );
}

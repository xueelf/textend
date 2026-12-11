import { $, argv, fileURLToPath, write } from 'bun';

import config from '../mygo.json' with { type: 'json' };
import { collectLicenses } from './licenses.ts';

interface GoEnvironment {
  GOOS: string;
  GOARCH: string;
  GOHOSTOS: string;
  GOHOSTARCH: string;
  GOROOT: string;
  GOVERSION: string;
}

const root = fileURLToPath(new URL('..', import.meta.url));
const output = root + config.out;
const work = `${output}/.package-${crypto.randomUUID()}`;

$.cwd(root);

const go: GoEnvironment = await $`go env -json`.json();
const [platform = `${go.GOOS}/${go.GOARCH}`, ...flags] = argv.slice(2);

// 工具在宿主机运行，只有许可扫描和应用编译使用目标平台。
const env = {
  ...import.meta.env,
  GOOS: go.GOHOSTOS,
  GOARCH: go.GOHOSTARCH,
  GOROOT: go.GOROOT,
  GOFLAGS: '-tags=mygo_nowebview',
  CGO_ENABLED: '0',
  MYGO_INSPECTOR: '0',
};
$.env(env);

// 临时项目只包含配置和资源。即使构建中断，也不会在源码目录留下生成文件。
await $`mkdir -p ${work}`;

try {
  await $`cp -R resources ${work}/resources`;

  const licenses = await collectLicenses({ platform, output, work, env, goVersion: go.GOVERSION });
  const project = {
    ...config,
    main: root,
    out: output,
    resources: [...config.resources.map(path => root + path), licenses],
  };

  await write(`${work}/mygo.json`, JSON.stringify(project));
  await $`go tool mygo build ${flags} -platform ${platform} ${work}`;
} finally {
  await $`rm -rf ${work}`;
}

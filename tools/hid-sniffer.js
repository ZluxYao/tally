// 浏览器端 HID 抓包：在厂商的网页配置工具里录下它和键盘之间的所有报文。
//
// 用法：
//   1. Chrome / Edge 打开厂商的网页配置工具，但**先不要连键盘**
//   2. F12 → Console，粘贴这整个文件，回车
//   3. 现在才去点「连接设备」，然后在网页上逐项操作（改灯效、调亮度、传图案……），
//      每操作一步停一下，便于之后按时间戳分段
//   4. 回到 Console 执行 __tallyDump__()，日志会复制到剪贴板
//
// 为什么能这样抓：厂商网页用的 WebHID 和我们用的 hidapi 是同一套系统 HID，
// 报文字节完全一样。所以网页只是「抓规格的工具」——
// tally 运行时一行浏览器代码都不碰。
//
// ⚠️ 顺序很重要：必须先挂钩子，再连设备。
// 前身项目最大的坑就是在网页早就连上之后才挂钩子，于是握手命令根本没录到，
// 导致误判「这型号没有握手命令」，而实际上不先握手之后每条命令都被拒。
// **抓包里的缺席不等于不存在。**

(() => {
  if (window.__tallySniffer__) {
    console.warn('已经挂过钩子了，别挂两次。导出用 __tallyDump__()');
    return;
  }

  const log = [];
  window.__tallySniffer__ = log;

  // sendReport 的 data 可能是 ArrayBuffer、TypedArray 或 DataView，统一成字节
  const bytesOf = (x) => {
    if (x instanceof ArrayBuffer) return new Uint8Array(x);
    if (ArrayBuffer.isView(x)) return new Uint8Array(x.buffer, x.byteOffset, x.byteLength);
    return new Uint8Array(x);
  };
  const hex = (x) => [...bytesOf(x)].map((b) => b.toString(16).padStart(2, '0')).join(' ');
  const stamp = () => (performance.now() / 1000).toFixed(3).padStart(9);
  const h = (n) => '0x' + n.toString(16).padStart(2, '0');

  const origOpen = HIDDevice.prototype.open;
  HIDDevice.prototype.open = function () {
    log.push(
      `${stamp()} OPEN ${this.productName} vid=${h(this.vendorId)} pid=${h(this.productId)}`,
    );
    // 挂在 open 上而不是等页面自己挂：设备打开后可能立刻主动推一条信息过来，
    // 晚一步就漏掉了
    this.addEventListener('inputreport', (e) => {
      log.push(`${stamp()} IN   id=${e.reportId} ${hex(e.data)}`);
    });
    return origOpen.call(this).then((r) => {
      // usagePage 0xff60 / usage 0x61 就是 QMK Raw HID 的默认值，
      // 看到这组数字说明这把键盘大概率能用通用 qmkraw 驱动兜住
      for (const c of this.collections || []) {
        log.push(`${stamp()} COLL usagePage=${h(c.usagePage)} usage=${h(c.usage)}`);
      }
      return r;
    });
  };

  const origSend = HIDDevice.prototype.sendReport;
  HIDDevice.prototype.sendReport = function (reportId, data) {
    const b = bytesOf(data);
    log.push(`${stamp()} OUT  id=${reportId} len=${b.length} ${hex(b)}`);
    return origSend.call(this, reportId, data);
  };

  const origFeature = HIDDevice.prototype.sendFeatureReport;
  if (origFeature) {
    HIDDevice.prototype.sendFeatureReport = function (reportId, data) {
      const b = bytesOf(data);
      log.push(`${stamp()} FEAT id=${reportId} len=${b.length} ${hex(b)}`);
      return origFeature.call(this, reportId, data);
    };
  }

  window.__tallyDump__ = () => {
    const text = log.join('\n');
    navigator.clipboard.writeText(text).then(
      () => console.log(`已复制 ${log.length} 行到剪贴板`),
      () => console.log(text), // 剪贴板被拒就直接打出来
    );
    return `${log.length} 行`;
  };

  console.log('tally HID 抓包已挂上。现在再去连设备、再操作网页。导出：__tallyDump__()');
})();

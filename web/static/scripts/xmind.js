function setup() {
  return {
    async render(url) {
      var contentEl = document.getElementById('content')
      var container = contentEl.querySelector('xmind-viewer')
      if (!container) {
        var container = document.createElement('div')
        contentEl.innerHTML = ''
        contentEl.appendChild(container)
        container.style.height = '100vh'
      }

      try {
        var response = await fetch(url);
        var buffer = await response.arrayBuffer();
        var sheets = await XMindViewer.load(buffer)
        var graphData = XMindViewer.resolve(sheets[0]);
      } catch (e) {
        container.innerHTML = '<div style="color:red;">加载失败: ' + e.message + '</div>'
        return;
      }

      var graph = new G6.TreeGraph({
        container: container,
        layout: {
          type: "mindmap",
          direction: "H",
          // getHeight: () => {
          //   return 16;
          // },
          // getWidth: () => {
          //   return 16;
          // },
          // getVGap: () => {
          //   return 10;
          // },
          // getHGap: () => {
          //   return 50;
          // },
        },
        // // 画布宽高
        // width: rect.width,
        // height: rect.height,
        getVGap: () => {
          return 10;
        },
        getHGap: () => {
          return 40;
        },
        modes: {
          default: [
            {
              type: "collapse-expand",
              onChange: function onChange(item, collapsed) {
                const data = item.get("model");
                data.collapsed = collapsed;
                return true;
              },
            },
            "drag-canvas",
            "drag-node",
            "zoom-canvas",
          ],
        },
        defaultEdge: {
          type: "arc",
          style: {
            stroke: "#007acc",
            lineWidth: 1,
          },
          autoRotate: true,
        },
        defaultNode: {
          type: "rect",
          autoEllipsis: true,
          style: {
            radius: 4,
            stroke: '#007acc'
          },
          anchorPoints: [
            [0.5, 0.5]
          ],
          labelCfg: {
            style: {
              fill: '#000',
              fontSize: 14
            }
          }
        }
      });

      graph.data(graphData);
      graph.render();
      graph.fitView();
    }
  }
}
var xmind = setup()
function setup() {
  return {
    async render(url) {
      const response = await fetch(url);
      const buffer = await response.arrayBuffer();
      const sheets = await XMindViewer.load(buffer)
      const graphData = XMindViewer.resolve(sheets[0]);

      var container = document.createElement('div')
      document.getElementById('content').innerHTML = ''
      document.getElementById('content').appendChild(container)
      container.style.height = '100vh'
    
      var graph = new G6.TreeGraph({
        container: container,
        layout: {
          type: "mindmap",
          direction: "TB",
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
        modes: {
          default: [
            {
              type: "collapse-expand",
              onChange: function onChange(item, collapsed) {
                var data = item.get("model");
                data.collapsed = collapsed;
                return true;
              },
            },
            "drag-canvas",
            "zoom-canvas",
          ],
        },
        defaultEdge: {
          type: "arc",
          style: {
            stroke: "#555555",
            lineWidth: 2,
          },
        },
        defaultNode: {
          type: "rect",
        },
      });

      graph.data(graphData);
      graph.render();
      graph.fitView();
    }
  }
}
var xmind = setup()
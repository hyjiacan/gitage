const cache = {};

function previewImage(url, filename) {
  var content = $("#content").text("正在加载...");
  $("#preview-filename").text(filename);
  $("#preview-model").modal("show");

  var container = $('<div id="img-preview-container">');
  if (/\.svg/i.test(url)) {
    var svgContainer = $('<div class="svg-container">');
    loadSvg(url, svgContainer);
    container.append(svgContainer);
  } else {
    container.append(
      '<img src="' + url + '" alt="' + filename + '" class="img-fluid" /></div>'
    );
  }
  content.empty().append(container);

  var thumbs = $('<ul id="img-thumbs">');
  $("a.link-image-trigger").each(function () {
    var src =
      $("img", this).attr("src") ||
      $("span.link-img-preview-small.svg-container", this).attr("data-svg");

    var name = $.trim($("span:last", this).text());

    var item = $("<li>");
    item.attr("data-src", src);
    item.attr("title", name);
    item.click(function () {
      previewImage(src, name);
    });

    if (src === url) {
      item.addClass("active");
    } else {
      item.removeClass("active");
    }
    if (/\.svg/i.test(src)) {
      var svgContainer = $('<span class="svg-container">');
      loadSvg(src, svgContainer);
      item.append(svgContainer);
    } else {
      item.css("background-image", "url(" + src + ")");
    }
    thumbs.append(item);
  });

  content.append(thumbs);
}
function previewFile(url, filename) {
  var content = $("#content").text("正在加载...");
  $("#preview-filename").text(filename);
  $("#preview-model").modal("show");
  loadFile(url, filename);
}

function updateUserInfo() {
  var origin = new URL(repoUrl).origin;
  var catalog = $("ul.entity-list");
  catalog.find("span[data-user]").each(function () {
    var el = $(this);
    var user = el.attr("data-user");
    el.text(user[0]).attr("title", "用户 " + user + " 最后更新");
    getUserInfo(origin, user, function (info) {
      var title = "用户 " + info.name + " 最后更新";
      if (info.avatar) {
        el.before(
          $(
            '<img width="16" height="16"' +
              ' style="vertical-align: -3px;margin-right: 2px" title="' +
              title +
              '"" alt="' +
              info.name +
              '">'
          ).attr("src", info.avatar)
        );
        el.hide();
        return;
      }
      el.text(info.name[0]).attr("title", title);
    });
  });

  const items = catalog.find("span[datetime]");

  items.sort(function (a, b) {
    const timestampA = new Date($(a).attr("datetime"));
    const timestampB = new Date($(b).attr("datetime"));
    return timestampB - timestampA;
  });

  const now = new Date();
  const day = 12 * 60 * 60 * 1000;
  items.each(function () {
    const date = new Date($(this).attr("datetime"));
    if (now - date > day) {
      return;
    }
    $(this).css("color", "red");
  });
}
updateUserInfo();

function loadSvg(url, target, handler) {
  if (cache.hasOwnProperty(url)) {
    var content = cache[url];
    var svg = $(content);
    if (handler) {
      handler(svg);
    }
    target.append(svg);
    return;
  }
  $.get(url).then(function(content) {
    cache[url] = content;
    var svg = $(content);
    if (handler) {
      handler(svg);
    }
    target.append(svg);
  });
}

$("span.svg-container").each(function () {
  var el = $(this);
  loadSvg(this.dataset.svg, el, function (svg) {
    var size;
    if (el.hasClass("link-img-preview-small")) {
      size = 20;
    } else {
      size = 200;
    }
    svg.attr("height", size.toString() + "px");
    svg.attr("width", size.toString() + "px");
  });
});
